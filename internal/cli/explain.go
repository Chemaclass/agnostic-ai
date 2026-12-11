package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// contribution describes one downstream output that a single source
// spec contributes to.
type contribution struct {
	Target  string `json:"target"`
	Path    string `json:"path"`
	Section string `json:"section,omitempty"`
	Mode    string `json:"mode"` // "full", "section", or "key"
}

// explainOutput is the JSON envelope for `explain --json`.
type explainOutput struct {
	Version       string         `json:"version"`
	Command       string         `json:"command"`
	Spec          explainSpecRef `json:"spec"`
	Contributions []contribution `json:"contributions"`
	// WouldEmitIfEnabled lists outputs from adapters that are NOT in the
	// project's configured targets. Helps authors anticipate the impact
	// of enabling a new target without having to edit and re-sync.
	WouldEmitIfEnabled []contribution `json:"would_emit_if_enabled"`
	// ModelTier and Models report the tier and the model and effort the
	// spec resolves to on each configured target it reaches.
	ModelTier    string              `json:"model_tier,omitempty"`
	Models       []explainModel      `json:"models,omitempty"`
	Capabilities []explainCapability `json:"capabilities,omitempty"`
	Overrides    []explainOverride   `json:"overrides,omitempty"`
}

type explainSpecRef = specSourceRef

func newExplainCmd() *cobra.Command {
	var (
		jsonOut       bool
		userLevel     bool
		file          string
		target        string
		inputs        bool
		context       bool
		layers        bool
		inspectCfg    *config.Config
		inspectBundle spec.Bundle
	)
	cmd := &cobra.Command{
		Use:   "explain <spec | AAI-NNN | LINTNNN> | --file <path> --target <name> | --context --target <name>",
		Short: "List every output file and section a spec contributes to, describe an error code, or show the instructions configured for a source file.",
		Long: "Reverse provenance: takes one spec and shows where it lands in " +
			"each target's emission. Pairs with the `<!-- source: ... -->` " +
			"forward markers adapters write into merged documents.\n\n" +
			"When the argument matches an `AAI-NNN` error code or a `LINTNNN` " +
			"lint code, prints the code's title, cause, and suggested fix instead.\n\n" +
			"With --file and --target, starts from a project file instead: lists " +
			"each configured instruction the target would read, its canonical " +
			"source, output path, selector, and why it matches or not. This is " +
			"configured applicability, not a record of the model's active context. " +
			"Cursor, Claude Code, and Codex are supported. Writes nothing.\n\n" +
			"With --context and --target, ranks estimated words and bytes by " +
			"canonical source, separating startup text from on-demand bodies. " +
			"Add --file to classify matching scoped rules where target discovery is known.",
		Example: `  # Human-readable
  agnostic-ai explain rules/conventional-commits.md

  # Machine-readable, for editor extensions or scripts
  agnostic-ai explain rules/conventional-commits.md --json

  # Which sources replace or extend a spec
  agnostic-ai explain rules/conventional-commits.md --layers

  # Where sync --scope user places a user-level spec, per target
  agnostic-ai explain --scope user settings/defaults.yaml

  # Look up an error code
  agnostic-ai explain AAI-001

  # Look up a lint code
  agnostic-ai explain LINT011

  # Which Cursor instructions are configured for a source file
  agnostic-ai explain --file services/payments/handler.go --target cursor

  # Which Claude Code instructions are configured for a source file
  agnostic-ai explain --file services/payments/handler.go --target claude

  # Which Codex instructions are configured for a source file
  agnostic-ai explain --file services/payments/handler.go --target codex

  # Every file whose change can change an output, for a hook's trigger list
  agnostic-ai explain --inputs

  # Rank startup sources separately from on-demand bodies
  agnostic-ai explain --context --target codex --json`,
		Args: cobra.MaximumNArgs(1),
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, args []string) (checkErr error) {
			switch {
			case layers:
				if len(args) != 1 || userLevel || file != "" || target != "" || inputs || context {
					return errs.Coded(errs.CodeFlagConflict, "--layers requires one spec and cannot be combined with --scope user, --file, --target, --inputs, or --context")
				}
				if code := canonicalCode(args[0]); errs.IsCode(code) || isLintCode(code) {
					return errs.Coded(errs.CodeFlagConflict, "--layers requires a spec path or builtin reference, not an error or lint code")
				}
			case context:
				if len(args) > 0 || userLevel || inputs || target == "" {
					return errs.Coded(errs.CodeFlagConflict, "--context requires --target and cannot be combined with a spec, --scope user, or --inputs")
				}
			case inputs:
				if len(args) > 0 || file != "" || target != "" || userLevel {
					return errs.Coded(errs.CodeFlagConflict, "--inputs takes no spec and cannot be combined with --file, --target, or --scope user")
				}
			default:
				if err := validateExplainInput(args, file, target); err != nil {
					return err
				}
				if userLevel && file != "" {
					return errs.Coded(errs.CodeFlagConflict, "--scope user cannot be combined with --file")
				}
			}
			if file != "" {
				// The context view reports missing, unreadable and directory paths as notes.
				if _, _, err := explainFilePath(file, target, ".", context); err != nil {
					return codeFileFlagError(err)
				}
			}
			if context || file != "" {
				defer cleanupFailedProjectCheck(&checkErr)
				var err error
				inspectCfg, inspectBundle, err = loadProjectFor(cmd, ".")
				if err != nil {
					return err
				}
				if !slices.Contains(inspectCfg.Targets, target) {
					return notATargetError(target, inspectCfg.Targets)
				}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				args[0] = canonicalCode(args[0])
			}
			if layers {
				return runExplainLayers(cmd, args[0], jsonOut)
			}
			if context {
				return runExplainContext(cmd, inspectCfg, inspectBundle, target, file, jsonOut)
			}
			if inputs {
				return runExplainInputs(cmd, jsonOut)
			}
			if file != "" {
				return runExplainForFile(cmd, inspectCfg, inspectBundle, file, target, jsonOut)
			}
			if errs.IsCode(args[0]) {
				return runExplainCode(cmd, errs.Code(args[0]), jsonOut)
			}
			if isLintCode(args[0]) {
				return runExplainLintCode(cmd, args[0], jsonOut)
			}
			if userLevel {
				return runExplainUser(cmd, args[0], jsonOut)
			}
			return runExplainSpec(cmd, args[0], jsonOut)
		},
	}
	cmd.Flags().BoolVar(&layers, "layers", false, "Show the project source layers that replace or extend this spec.")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Output as JSON for editor extensions and scripts.")
	addScopeFlag(cmd, &userLevel, "Explain a spec in $AGNOSTIC_AI_HOME (default ~/.agnostic-ai) or its local/ layer: the user-level file, section, or settings key sync --scope user writes for each target.")
	cmd.Flags().StringVar(&file, "file", "", "Project file to inspect instead of a spec. Requires --target.")
	cmd.Flags().StringVar(&target, "target", "", "Configured target for --context, or instructions --file reports ("+strings.Join(fileContextTargets, ", ")+").")
	cmd.Flags().BoolVar(&inputs, "inputs", false, "List every file and directory whose change can change a generated output, one per line, for a git hook's trigger list.")
	cmd.Flags().BoolVar(&context, "context", false, "Rank estimated words and bytes by canonical source; separate startup context from on-demand bodies. Requires --target; optional --file for "+strings.Join(fileContextTargets, ", ")+".")
	return cmd
}

func runExplainSpec(cmd *cobra.Command, query string, jsonOut bool) error {
	cfg, bundle, err := loadProjectFor(cmd, ".")
	if err != nil {
		return err
	}
	entry, err := findExplainSpec(query, bundle)
	if err != nil {
		return err
	}
	configured, extra, err := computeContributions(entry, bundle, cfg)
	if err != nil {
		return err
	}
	overrides := explainSkillOverrides(entry, cfg, bundle)
	if jsonOut {
		if configured == nil {
			configured = []contribution{}
		}
		if extra == nil {
			extra = []contribution{}
		}
		return emitExplainJSON(cmd, explainOutput{
			Version:            "1",
			Command:            "explain",
			Spec:               entrySourceRef(entry),
			Contributions:      configured,
			WouldEmitIfEnabled: extra,
			ModelTier:          entry.ModelTier,
			Models:             explainModels(entry, configured),
			Capabilities:       explainCapabilities(entry, cfg, bundle.Settings...),
			Overrides:          overrides,
		})
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s →\n", term.Printable(entrySourceText(entry)))
	if len(configured) == 0 {
		_, _ = fmt.Fprintln(out, "  (no configured target emits output for this spec)")
	}
	for _, c := range configured {
		_, _ = fmt.Fprintf(out, "  %s\n", formatContribution(c))
	}
	printExplainModels(out, entry.ModelTier, explainModels(entry, configured))
	printExplainCapabilities(out, explainCapabilities(entry, cfg, bundle.Settings...))
	printWouldEmitIfEnabled(out, extra, outputFor(cmd))
	printExplainSkillOverrides(out, overrides)
	return nil
}

// printWouldEmitIfEnabled reports the targets outside the config that
// would also take the spec. The rows are listed under -v only: by
// default they outnumber the answer several times over.
func printWouldEmitIfEnabled(out io.Writer, extra []contribution, outputs ...runOutput) {
	level := selectOutput(outputs).Verbosity
	if len(extra) == 0 || level < levelDefault {
		return
	}
	_, _ = fmt.Fprintln(out, "")
	if level == levelDefault {
		targets := map[string]struct{}{}
		for _, c := range extra {
			targets[c.Target] = struct{}{}
		}
		noun := "targets"
		if len(targets) == 1 {
			noun = "target"
		}
		_, _ = fmt.Fprintf(out, "would also emit for %d %s not enabled; pass -v to list them\n", len(targets), noun)
		return
	}
	_, _ = fmt.Fprintln(out, "would emit if enabled:")
	for _, c := range extra {
		_, _ = fmt.Fprintf(out, "  %s\n", formatContribution(c))
	}
}

func formatContribution(c contribution) string {
	path := term.Printable(filepath.ToSlash(c.Path))
	if c.Mode == "full" {
		return fmt.Sprintf("[%s] %s (full file)", c.Target, path)
	}
	if c.Mode == "key" {
		return fmt.Sprintf("[%s] %s (key %q)", c.Target, path, c.Section)
	}
	if c.Section != "" {
		return fmt.Sprintf("[%s] %s (section %q)", c.Target, path, c.Section)
	}
	return fmt.Sprintf("[%s] %s (partial)", c.Target, path)
}

// computeContributions classifies each emitted file as either fully
// owned by the spec or as one section among many. Returns two slices:
// contributions from configured targets and contributions from
// not-configured-but-built-in adapters.
//
// Strategy: render every adapter twice — once with the full bundle,
// once with the bundle minus the spec — and compare. If the path
// disappears, the spec owns the file; if the content shrinks, the spec
// contributes a section. Avoids parsing each adapter's output format.
func computeContributions(e spec.Entry, b spec.Bundle, cfg *config.Config) ([]contribution, []contribution, error) {
	view := *cfg
	view.OnUnsupported = "silent"
	cfg = &view
	defer holdStateFile(".")()

	withoutSpec := bundleWithout(b, e)
	configuredSet := make(map[string]struct{}, len(cfg.Targets))
	for _, t := range cfg.Targets {
		configuredSet[t] = struct{}{}
	}

	names := adapters.Names()
	type emitted struct {
		found []contribution
		err   error
	}
	// Each adapter's two captures are independent of every other
	// adapter's. As in sync's parallel emit, adapters run in batches that
	// share the provenance-header setting, the one user they toggle.
	// Each worker keeps only what it found, not its captures, and results
	// merge in name order.
	results := make([]emitted, len(names))
	orig := adapters.ProvenanceEnabled()
	defer adapters.SetProvenanceEnabled(orig)
	// Each worker holds two full captures; past four workers the run gets
	// little faster while memory keeps growing (500 specs: 0.83 s and
	// 98 MB at four, 0.73 s and 164 MB at ten).
	sem := make(chan struct{}, min(runtime.GOMAXPROCS(0), explainWorkers))
	for _, batch := range provenanceBatches(cfg, names) {
		adapters.SetProvenanceEnabled(batch.provenance)
		var wg sync.WaitGroup
		for _, i := range batch.indices {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				results[i].found, results[i].err = specContributions(names[i], e, b, withoutSpec, cfg)
			})
		}
		wg.Wait()
	}

	var configured, extra []contribution
	for i, name := range names {
		if err := results[i].err; err != nil {
			if _, ok := configuredSet[name]; !ok {
				continue
			}
			if !strings.HasPrefix(err.Error(), name+":") {
				err = fmt.Errorf("%s: %w", name, err)
			}
			return nil, nil, err
		}
		for _, c := range results[i].found {
			addContribution(&configured, &extra, configuredSet, c)
		}
	}
	// Rule bodies inlined into an entry-point file (AGENTS.md, GEMINI.md,
	// CONVENTIONS.md, ...) are written by sync's entry-point distribution,
	// not by any adapter's Emit, so the capture sweep above never sees
	// them. Credit them explicitly.
	if e.Kind == spec.KindRule && ruleReachesAppendix(b, e) {
		single := singleEntryBundle(e)
		for path, tgts := range inlinedRuleEntryPoints(cfg, adapters.Names()) {
			for _, t := range tgts {
				// A rule limited to other targets, or a built-in rule left
				// out of a file its readers disagree on, never reaches t.
				if _, ok := entryPointRuleFile(cfg, t, e, single); !ok {
					continue
				}
				addContribution(&configured, &extra, configuredSet, contribution{
					Target: t, Path: path, Section: e.Name, Mode: "section",
				})
			}
		}
		// A target reading that block writes no rule file of its own
		// for e, so the entry point is where e reaches it.
		for _, name := range adapters.Names() {
			if !adapters.InlinesRulesIntoEntryPoint(name) && adapters.RuleInEntryPoint(cfg, b, name, e) {
				addContribution(&configured, &extra, configuredSet, contribution{
					Target: name, Path: adapters.RootInstructionsPath(cfg, name), Section: e.Name, Mode: "section",
				})
			}
		}
	}

	sortContribs(configured)
	sortContribs(extra)
	return configured, extra, nil
}

// ruleReachesAppendix reports whether removing e changes the inlined rules
// appendix, i.e. the rule contributes a body to entry-point inliners. A
// rule with neither globs nor scope always does; the diff guards against
// a spec somehow absent from the bundle.
func ruleReachesAppendix(b spec.Bundle, e spec.Entry) bool {
	return adapters.RenderRulesAppendix(b) != adapters.RenderRulesAppendix(bundleWithout(b, e))
}

// inlinedRuleEntryPoints maps each entry-point path to the targets that
// inline rule bodies into it (codex/gemini/aider/amp/warp/opencode). A
// shared path like AGENTS.md lists every consumer. Targets on the legacy
// rules-file layout are skipped: the adapter owns that write, so the
// capture sweep already credits it.
func inlinedRuleEntryPoints(cfg *config.Config, targets []string) map[string][]string {
	out := map[string][]string{}
	for _, t := range targets {
		if !adapters.InlinesRulesIntoEntryPoint(t) || adapters.HasLegacyRulesFile(cfg, t) {
			continue
		}
		p := adapters.EntryPointPath(cfg, t)
		if p == "" || p == adapters.AgnosticEntryPointPath {
			continue
		}
		out[p] = append(out[p], t)
	}
	return out
}

func addContribution(configured, extra *[]contribution, configuredSet map[string]struct{}, c contribution) {
	if _, ok := configuredSet[c.Target]; ok {
		*configured = append(*configured, c)
		return
	}
	*extra = append(*extra, c)
}

func sortContribs(c []contribution) {
	sort.SliceStable(c, func(i, j int) bool {
		if c[i].Target != c[j].Target {
			return c[i].Target < c[j].Target
		}
		return c[i].Path < c[j].Path
	})
}

// bundleWithout returns a copy of b with the given entry removed.
// Identity is by Path, which is unique within a bundle.
func bundleWithout(b spec.Bundle, e spec.Entry) spec.Bundle {
	return spec.Bundle{
		Agents:       filterEntries(b.Agents, e.Path),
		Skills:       filterEntries(b.Skills, e.Path),
		Rules:        filterEntries(b.Rules, e.Path),
		Hooks:        filterEntries(b.Hooks, e.Path),
		MCPs:         filterEntries(b.MCPs, e.Path),
		Commands:     filterEntries(b.Commands, e.Path),
		Settings:     filterEntries(b.Settings, e.Path),
		Reviews:      filterEntries(b.Reviews, e.Path),
		Environments: filterEntries(b.Environments, e.Path),
		Ignores:      filterEntries(b.Ignores, e.Path),
	}.WithSharedOnlyKindsFrom(b)
}

func filterEntries(entries []spec.Entry, excludePath string) []spec.Entry {
	out := make([]spec.Entry, 0, len(entries))
	for _, e := range entries {
		if e.Path == excludePath {
			continue
		}
		out = append(out, e)
	}
	return out
}

// explainCodeOutput is the JSON envelope for `explain <AAI-NNN>`.
type explainCodeOutput struct {
	Version string `json:"version"`
	Command string `json:"command"`
	Code    string `json:"code"`
	Title   string `json:"title"`
	Cause   string `json:"cause"`
	Fix     string `json:"fix"`
}

// runExplainCode prints the registry entry for an error code, or
// errors when the code is not registered.
func runExplainCode(cmd *cobra.Command, code errs.Code, jsonOut bool) error {
	entry, ok := errs.Lookup(code)
	if !ok {
		return fmt.Errorf("unknown error code: %s (see https://agnostic-ai.org/docs/errors/ for the list)", code)
	}
	if jsonOut {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(explainCodeOutput{
			Version: "1",
			Command: "explain",
			Code:    string(entry.Code),
			Title:   entry.Title,
			Cause:   entry.Cause,
			Fix:     entry.Fix,
		})
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s: %s\n", entry.Code, entry.Title)
	_, _ = fmt.Fprintf(out, "\nCause:\n  %s\n", entry.Cause)
	_, _ = fmt.Fprintf(out, "\nFix:\n  %s\n", entry.Fix)
	return nil
}

// emitExplainJSON serializes an explainOutput with stable indentation.
// `explain` carries a different envelope than sync/revert/doctor (which
// share jsonOutput), so it gets its own emitter.
func emitExplainJSON(cmd *cobra.Command, v explainOutput) error {
	for i := range v.Contributions {
		v.Contributions[i].Path = filepath.ToSlash(v.Contributions[i].Path)
	}
	for i := range v.WouldEmitIfEnabled {
		v.WouldEmitIfEnabled[i].Path = filepath.ToSlash(v.WouldEmitIfEnabled[i].Path)
	}
	return writeEscapedJSON(cmd.OutOrStdout(), v)
}

// explainWorkers caps how many adapters explain renders at once.
const explainWorkers = 4

// specContributions renders target with and without e and returns the
// files e owns or contributes a section to, in emit order.
func specContributions(target string, e spec.Entry, b, withoutSpec spec.Bundle, cfg *config.Config) ([]contribution, error) {
	adapter, err := adapters.Resolve(target)
	if err != nil {
		return nil, nil
	}
	full, err := captureEmit(adapter, b, cfg, adapters.DiscardNotes)
	if err != nil {
		return nil, err
	}
	minus, err := captureEmit(adapter, withoutSpec, cfg, adapters.DiscardNotes)
	if err != nil {
		return nil, err
	}
	minusByPath := make(map[string]string, len(minus))
	for _, f := range minus {
		minusByPath[f.Path] = f.Content
	}
	var found []contribution
	for _, f := range full {
		before, present := minusByPath[f.Path]
		switch {
		case !present:
			found = append(found, contribution{Target: target, Path: f.Path, Mode: "full"})
		case before != f.Content:
			found = append(found, contribution{Target: target, Path: f.Path, Section: e.Name, Mode: "section"})
		}
	}
	return found, nil
}
