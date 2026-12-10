package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

type statusResult struct {
	ProjectName  string
	Layers       []layerInfo
	Specs        specCounts
	Targets      []string
	LastSync     *time.Time
	FilesChanged *int
	DriftFiles   int
}

type layerInfo struct {
	Name    string
	Path    string
	Builtin *builtinRef
}

type specCounts struct {
	Agents       int
	Skills       int
	Rules        int
	Hooks        int
	MCPs         int
	Commands     int
	Settings     int
	Reviews      int
	Environments int
	Ignores      int
}

func newStatusCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "status",
		Args:  cobra.NoArgs,
		Short: "Show project configuration and sync state.",
		Example: `  # Print project status
  agnostic-ai status

  # Output as JSON for editor extensions or dashboards
  agnostic-ai status --json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := gatherStatusWithRequirements(".", requirementsFor(cmd), outputFor(cmd))
			if err != nil {
				return err
			}
			if jsonOut {
				return printStatusJSON(cmd, r)
			}
			printStatus(cmd, r)
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON")
	addProjectOnlyScopeFlag(cmd, "`agnostic-ai sync --scope user --check` reports user-level drift")
	return cmd
}

// gatherStatus reads the state file once and hands that read to the
// drift count and the last sync line.
func gatherStatusWithRequirements(projectRoot string, requirements requirementOptions, outputs ...runOutput) (*statusResult, error) {
	ledger := readLedger(projectRoot)
	ledger.warnNewer()
	abs, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	cfg, b, err := loadProjectWithRequirements(projectRoot, requirements, outputs...)
	if err != nil {
		return nil, err
	}

	driftFiles, allPaths, err := statusDrift(cfg, b, ledger, outputs...)
	if err != nil {
		return nil, err
	}

	syncedAt, filesChanged := readSyncState(ledger, allPaths)
	layers, err := buildLayerInfos(projectRoot, cfg)
	if err != nil {
		return nil, err
	}

	return &statusResult{
		ProjectName:  filepath.Base(abs),
		Layers:       layers,
		Specs:        countSpecs(b),
		Targets:      cfg.Targets,
		LastSync:     syncedAt,
		FilesChanged: filesChanged,
		DriftFiles:   driftFiles,
	}, nil
}

// statusDrift counts the files `sync --check` reports as drift, from the
// drift reports it builds, and returns every path sync would write (for
// the mtime fallback). It skips the checks that stop a sync, so status
// still reports where `sync --check` fails for another reason.
func statusDrift(cfg *config.Config, b spec.Bundle, ledger ledgerSnapshot, outputs ...runOutput) (driftFiles int, allPaths []string, err error) {
	// With no targets kept, sync writes nothing, so nothing can drift.
	if noTargetsKept(cfg) {
		return 0, nil, nil
	}
	out := selectOutput(outputs)
	if out.Notes == adapters.DefaultNotes() {
		out.Notes = adapters.NewNotes(adapters.SharedWarner(adapters.Warner()))
	}
	reports, err := collectUncheckedDrift(ledger, cfg, b, nil, nil, "", nil, out)
	if err != nil {
		return 0, nil, err
	}
	if reports, err = previewMergedLeftovers(reports, ledger.state, cfg.Sync.Unmanaged, false); err != nil {
		return 0, nil, err
	}
	for _, r := range reports {
		for _, list := range [][]adapters.CapturedFile{r.Current, r.Missing, r.Stale, r.Edited} {
			for _, f := range list {
				allPaths = append(allPaths, f.Path)
			}
		}
	}
	// Targets that share a file, such as .agents/skills/, count it once.
	counted := map[string]bool{}
	for _, rec := range driftRecords(reports) {
		counted[filepath.ToSlash(filepath.Clean(rec.Path))] = true
	}
	return len(counted), allPaths, nil
}

// readSyncState takes the last sync from the state file the caller read.
// If that is absent or does not parse, it falls back to the newest mtime
// across fallbackPaths. Returns (nil, nil) when no timestamp can be
// determined.
func readSyncState(ledger ledgerSnapshot, fallbackPaths []string) (syncedAt *time.Time, filesChanged *int) {
	if s := ledger.state; ledger.parseErr == nil && !s.SyncedAt.IsZero() {
		return &s.SyncedAt, &s.FilesChanged
	}
	var newest time.Time
	for _, p := range fallbackPaths {
		info, statErr := os.Stat(p)
		if statErr != nil {
			continue
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	if !newest.IsZero() {
		return &newest, nil
	}
	return nil, nil
}

// buildLayerInfos returns display-friendly layer entries. The display path for
// each layer is the directory that contains the spec subdirectories.
func buildLayerInfos(projectRoot string, cfg *config.Config) ([]layerInfo, error) {
	layers, err := resolveLayers(projectRoot, cfg)
	if err != nil {
		return nil, err
	}
	infos := make([]layerInfo, 0, len(layers))
	for _, l := range layers {
		if l.Name == layerNameBuiltin {
			origin := builtinForEntry(spec.Entry{Layer: l.Name, Path: filepath.Join(l.Root, ".complete")})
			infos = append(infos, layerInfo{Name: l.Name, Builtin: origin})
			continue
		}
		displayPath := filepath.Dir(filepath.Join(l.Root, l.Sources.Agents))
		if rel, inside := filealias.PathBelow(projectRoot, displayPath); inside {
			displayPath = rel
		}
		infos = append(infos, layerInfo{Name: l.Name, Path: displayPath + "/"})
	}
	return infos, nil
}

func countSpecs(b spec.Bundle) specCounts {
	return specCounts{
		Agents:       len(b.Agents),
		Skills:       len(b.Skills),
		Rules:        len(b.Rules),
		Hooks:        len(b.Hooks),
		MCPs:         len(b.MCPs),
		Commands:     len(b.Commands),
		Settings:     len(b.Settings),
		Reviews:      len(b.Reviews),
		Environments: len(b.Environments),
		Ignores:      len(b.Ignores),
	}
}

// printStatus prints one "Label: value" line per fact, each value in the
// column the longest label sets.
func printStatus(cmd *cobra.Command, r *statusResult) {
	line := func(label, value string) {
		cmd.Println(strings.TrimRight(fmt.Sprintf("%-10s %s", label+":", value), " "))
	}
	line("Project", r.ProjectName)

	parts := make([]string, len(r.Layers))
	for i, l := range r.Layers {
		if l.Builtin != nil {
			parts[i] = l.Builtin.String()
		} else {
			parts[i] = fmt.Sprintf("%s (%s)", term.Printable(l.Name), term.Printable(l.Path))
		}
	}
	line("Layers", strings.Join(parts, ", "))
	line("Specs", formatSpecCounts(r.Specs))
	line("Targets", printableNames(r.Targets))

	switch {
	case r.LastSync == nil:
		line("Last sync", "unknown")
	case r.FilesChanged != nil:
		line("Last sync", fmt.Sprintf("%s (%d file%s changed)",
			r.LastSync.Local().Format("2006-01-02 15:04"), *r.FilesChanged, plural(*r.FilesChanged)))
	default:
		line("Last sync", r.LastSync.Local().Format("2006-01-02 15:04"))
	}

	if r.DriftFiles == 0 {
		line("Drift", "in sync")
	} else {
		line("Drift", fmt.Sprintf("%d file%s out of date (run `agnostic-ai sync` or `agnostic-ai doctor --fix`)",
			r.DriftFiles, plural(r.DriftFiles)))
	}
	if len(r.Targets) == 0 {
		warnEmptyTargets(cmd.OutOrStdout())
	}
}

func printStatusJSON(cmd *cobra.Command, r *statusResult) error {
	type layerJSON struct {
		Name    string      `json:"name"`
		Path    string      `json:"path"`
		Layer   string      `json:"layer,omitempty"`
		Builtin *builtinRef `json:"builtin,omitempty"`
	}
	type specJSON struct {
		Agents       int `json:"agents"`
		Skills       int `json:"skills"`
		Rules        int `json:"rules"`
		Hooks        int `json:"hooks"`
		MCPs         int `json:"mcps"`
		Commands     int `json:"commands"`
		Settings     int `json:"settings"`
		Reviews      int `json:"reviews"`
		Environments int `json:"environments"`
		Ignores      int `json:"ignores"`
	}
	type statusJSON struct {
		Project              string      `json:"project"`
		Layers               []layerJSON `json:"layers"`
		Specs                specJSON    `json:"specs"`
		Targets              []string    `json:"targets"`
		LastSync             *string     `json:"last_sync"`
		FilesChangedLastSync *int        `json:"files_changed_last_sync"`
		DriftFiles           int         `json:"drift_files"`
	}

	out := statusJSON{
		Project: r.ProjectName,
		Layers:  make([]layerJSON, len(r.Layers)),
		Specs: specJSON{
			Agents:       r.Specs.Agents,
			Skills:       r.Specs.Skills,
			Rules:        r.Specs.Rules,
			Hooks:        r.Specs.Hooks,
			MCPs:         r.Specs.MCPs,
			Commands:     r.Specs.Commands,
			Settings:     r.Specs.Settings,
			Reviews:      r.Specs.Reviews,
			Environments: r.Specs.Environments,
			Ignores:      r.Specs.Ignores,
		},
		Targets:              r.Targets,
		FilesChangedLastSync: r.FilesChanged,
		DriftFiles:           r.DriftFiles,
	}
	for i, l := range r.Layers {
		out.Layers[i] = layerJSON{Name: l.Name, Path: filepath.ToSlash(l.Path), Builtin: l.Builtin}
		if l.Builtin != nil {
			out.Layers[i].Layer = layerNameBuiltin
		}
	}
	if r.LastSync != nil {
		s := r.LastSync.UTC().Format(time.RFC3339)
		out.LastSync = &s
	}

	return writeEscapedJSON(cmd.OutOrStdout(), out)
}

func formatSpecCounts(s specCounts) string {
	var parts []string
	for _, kind := range []struct {
		count    int
		singular string
	}{
		{s.Rules, "rule"}, {s.Agents, "agent"}, {s.Skills, "skill"}, {s.Hooks, "hook"}, {s.MCPs, "mcp"},
		{s.Commands, "command"}, {s.Settings, "settings"}, {s.Reviews, "review"},
		{s.Environments, "environment"}, {s.Ignores, "ignore"},
	} {
		if kind.count == 0 {
			continue
		}
		name := kind.singular
		if kind.count != 1 && name != "settings" {
			name += "s"
		}
		parts = append(parts, fmt.Sprintf("%d %s", kind.count, name))
	}
	if len(parts) == 0 {
		return "none (add one with `agnostic-ai new rule <name>`)"
	}
	return strings.Join(parts, ", ")
}
