package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/term"
)

// whySource describes one source spec that contributes to the emitted file.
type whySource struct {
	Kind    string      `json:"kind"`
	Name    string      `json:"name"`
	Path    string      `json:"path"`
	Mode    string      `json:"mode"` // "full" or "section"
	Layer   string      `json:"layer,omitempty"`
	Builtin *builtinRef `json:"builtin,omitempty"`
}

// whyOutput is the JSON envelope for `why --format json`.
type whyOutput struct {
	Version    string `json:"version"`
	Command    string `json:"command"`
	File       string `json:"file"`
	Target     string `json:"target"`
	Configured bool   `json:"configured"`
	// Readers lists the configured targets that load a root instructions
	// file at session start, in `targets` order. Absent for any other
	// file and when the list cannot be trusted to be complete.
	Readers    []string    `json:"readers,omitempty"`
	OutputKeys []string    `json:"output_keys"`
	Sources    []whySource `json:"sources"`
	LastSync   *string     `json:"last_sync"`
	// Exists reports whether the file is on disk: null when that could
	// not be checked, with the reason in existsErr.
	Exists    *bool `json:"exists"`
	existsErr error
	// folder says a folder sits at the file's path.
	folder bool
	// BlockedBy is "directory" when a folder sits at the file's path,
	// so sync cannot write the file until the folder is gone.
	BlockedBy string `json:"blocked_by,omitempty"`
}

func newWhyCmd() *cobra.Command {
	var format string
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "why <file>",
		Short: "Trace an emitted file back to the source specs and adapter that produced it.",
		Long: "Reverse provenance for an emitted file. Reports the adapter that " +
			"wrote it, the source specs it came from, the `outputs.<target>.*` " +
			"config keys used to resolve the path, and the last sync timestamp.",
		Example: `  # Human-readable
  agnostic-ai why .claude/rules/no-console-log.md

  # Machine-readable
  agnostic-ai why .claude/rules/no-console-log.md --format json`,
		Args: cobra.ExactArgs(1),
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			// RunE reads the resolved format.
			var err error
			if format, err = formatWithJSONFlag(cmd, format, jsonOut, "json"); err != nil {
				return err
			}
			if format != "" && format != "text" && format != "json" {
				return errs.Coded(errs.CodeFlagConflict, "--format: expected %q or %q, got %q", "text", "json", format)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ledger := readLedger(".")
			ledger.warnNewer()
			defer holdCaptureState(ledger.state)()
			cfg, bundle, err := loadProjectFor(cmd, ".")
			if err != nil {
				return err
			}
			report, err := traceFile(args[0], cfg, bundle, ".")
			if err != nil {
				return err
			}
			report.LastSync = lastSyncTimestamp(ledger)
			if format == "json" {
				return emitWhyJSON(cmd, report)
			}
			printWhyText(cmd, report)
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "Output format: text or json.")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "Same as --format json.")
	addProjectOnlyScopeFlag(cmd, "user-level files have no trace back to a spec; `agnostic-ai explain --scope user <path under the user source>` goes the other way, from a spec to its files")
	return cmd
}

// traceFile resolves the user-supplied path against every adapter in the
// registry. Returns the matching target, the source specs that contribute
// to the file and the outputs.<target>.* keys used to derive the path.
func traceFile(input string, cfg *config.Config, b spec.Bundle, projectRoot string) (whyOutput, error) {
	resolved, rel, err := normalizeInputPath(input, projectRoot)
	if err != nil {
		return whyOutput{}, err
	}
	if filepath.ToSlash(rel) == filepath.ToSlash(adapters.AgnosticEntryPointPath) {
		return whyOutput{}, fmt.Errorf("%s is the shared instructions body, not a generated file. sync copies it into every target's entry point (CLAUDE.md, AGENTS.md, GEMINI.md, ...)", input)
	}

	// Silence per-adapter capability warnings during the multi-adapter
	// capture sweep below.

	if err := adapters.ValidateScopedRules(cfg, b, cfg.Targets, projectLedger{}); err != nil {
		return whyOutput{}, err
	}
	target, hit, sameName, err := findEmittingAdapter(rel, resolved, b, cfg)
	if err != nil {
		return whyOutput{}, err
	}
	// A tool outside `targets` that reaches the file under another
	// spelling (its mirror links to the root AGENTS.md) does not own an
	// entry point a configured target writes.
	if target != "" && !slices.Contains(cfg.Targets, target) && filepath.ToSlash(filepath.Clean(hit.Path)) != filepath.ToSlash(filepath.Clean(rel)) {
		report, ok, err := traceEntryPointFile(rel, cfg, b)
		if err != nil {
			return whyOutput{}, err
		}
		if ok {
			return whyOnDisk(report, rel, projectRoot), nil
		}
	}
	if target == "" {
		// Entry-point files (AGENTS.md, GEMINI.md, CONVENTIONS.md, ...) are
		// written by sync's entry-point distribution, not by any adapter,
		// so findEmittingAdapter never finds a match for them. A generated
		// file that only shares the leaf name (Junie's `.junie/AGENTS.md`
		// mirror versus the root `AGENTS.md`) is a different file: it is
		// offered as a suggestion, never traced.
		report, ok, err := traceEntryPointFile(rel, cfg, b)
		if err != nil {
			return whyOutput{}, err
		}
		if ok {
			return whyOnDisk(report, rel, projectRoot), nil
		}
		// Checked after the adapter lookup: a source directory can also
		// be an output directory (sources.rules: .claude/rules).
		if isSourceFile(rel, b) {
			return whyOutput{}, fmt.Errorf("%s is a source spec, not a generated file. Run `agnostic-ai explain %s` to see the files it writes", input, filepath.ToSlash(rel))
		}
		if filepath.IsLocal(rel) {
			if err := whyNotAFileError(input, rel, b, cfg); err != nil {
				return whyOutput{}, err
			}
		}
		return whyOutput{}, whyUntrackedError(input, rel, projectRoot, sameName...)
	}

	adapter, err := adapters.Resolve(target)
	if err != nil {
		return whyOutput{}, err
	}
	sources, err := tracedSources(adapter, hit, b, cfg)
	if err != nil {
		return whyOutput{}, err
	}
	if mirror := adapters.SharedInstructionsMirror(target); mirror != "" && samePath(mirror, hit.Path) {
		sources = append([]whySource{instructionsSource(len(sources) > 0)}, sources...)
	}

	out := whyOutput{
		Version:    "1",
		Command:    "why",
		File:       filepath.ToSlash(rel),
		Target:     target,
		Configured: slices.Contains(cfg.Targets, target),
		OutputKeys: outputKeysUsed(cfg, target, hit),
		Readers:    whyReaders(rel, cfg, b),
		Sources:    sources,
	}
	return whyOnDisk(out, rel, projectRoot), nil
}

var errDanglingLink = errors.New("the path is a link whose target is missing")

// whyOnDisk records on the report whether the traced file rel is on
// disk. A folder at that path is not the file and blocks it. A path that leaves the
// project is not looked up.
func whyOnDisk(report whyOutput, rel, projectRoot string) whyOutput {
	if !filepath.IsLocal(rel) {
		report.existsErr = errors.New("the path is outside the project")
		return report
	}
	// rel has its links followed, so a link still at that path is one
	// that does not resolve. Lstat keeps the check off its target.
	fi, err := os.Lstat(filepath.Join(projectRoot, rel))
	if err == nil && fi.Mode()&os.ModeSymlink != 0 {
		err = errDanglingLink
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		report.existsErr = whyStatCause(err)
		return report
	}
	exists := err == nil && !fi.IsDir()
	// Only a file a configured target writes is blocked by the folder.
	// The current sync leaves any other folder alone.
	if report.folder = err == nil && fi.IsDir(); report.folder && report.Configured {
		report.BlockedBy = "directory"
	}
	report.Exists = &exists
	return report
}

// traceEntryPointFile reports where an entry-point file (CLAUDE.md,
// AGENTS.md, GEMINI.md, ...) comes from, following the blocks
// renderEntryPointFiles appends: the shared AGNOSTIC_AI.md body, then the
// rules inlined or imported for its readers, then the local extension.
// Returns false when rel is no configured target's managed entry point.
// The file is credited to the target whose rules it carries, or else to
// its first reader in `targets` order.
func traceEntryPointFile(rel string, cfg *config.Config, b spec.Bundle) (whyOutput, bool, error) {
	var consumers []string
	for _, t := range cfg.Targets {
		if p := managedEntryPoint(cfg, t); p != "" && samePath(p, rel) {
			consumers = append(consumers, t)
		}
	}
	if len(consumers) == 0 {
		return whyOutput{}, false, nil
	}
	target := consumers[0]
	committed := adapters.CommitsKind(cfg, config.GitignoreInstructions, consumers...)
	if committed {
		b = b.WithoutLocal(config.GitignoreCommitKinds(), cfg.Models)
	}
	var rules []spec.Entry
	if inliners := pathRuleInliners(cfg, consumers); len(inliners) > 0 {
		target = inliners[0]
		inlined, _ := withoutPartialBuiltinRules(b, consumers)
		rules = adapters.EntryPointRules(inlined, target, cfg).Rules
	} else if importer := pathRulesImporter(cfg, consumers); importer != "" {
		target = importer
		rules = adapters.EntryPointRules(b, importer, cfg).Rules
	} else if importer := pathLegacyRulesFileImporter(cfg, consumers); importer != "" {
		target = importer
		rules = adapters.EntryPointRules(b, importer, cfg).Rules
	}
	if _, err := refusedInstructions("."); err != nil {
		return whyOutput{}, false, err
	}
	local, _ := adapters.ReadLocalInstructions()
	if committed {
		local = ""
	}
	block, _ := memoryBlockFor(cfg, rel, consumers)
	memory := block != ""
	appended := len(rules) > 0 || local != "" || memory || cfg.Sync.TargetOverview

	sources := []whySource{instructionsSource(appended)}
	var ruleSources []whySource
	for _, r := range rules {
		ruleSources = append(ruleSources, whyEntrySource(r, "section"))
	}
	sort.SliceStable(ruleSources, func(i, j int) bool { return ruleSources[i].Name < ruleSources[j].Name })
	sources = append(sources, ruleSources...)
	if local != "" {
		sources = append(sources, whySource{Kind: "instructions", Name: "AGNOSTIC_AI.md (local)", Path: filepath.ToSlash(adapters.ProjectLocalEntryPointPath), Mode: "section"})
	}
	if memory {
		sources = append(sources, whySource{Kind: "instructions", Name: "shared memory import", Path: adapters.ProjectMemoryIndexPath, Mode: "section", Layer: layerNameBuiltin, Builtin: &builtinRef{Name: memoryBuiltin, Version: builtinVersion()}})
	}
	return whyOutput{
		Version:    "1",
		Command:    "why",
		File:       filepath.ToSlash(rel),
		Target:     target,
		Configured: true,
		Readers:    whyReaders(rel, cfg, b),
		OutputKeys: nil,
		Sources:    sources,
	}, true, nil
}

// managedEntryPoint returns the entry-point file sync writes for target
// t, or "" when t has none, the project marks it unmanaged, or a legacy
// rules file takes its place.
func managedEntryPoint(cfg *config.Config, t string) string {
	p := adapters.EntryPointPath(cfg, t)
	if p == "" || p == adapters.AgnosticEntryPointPath || cfg.IsUnmanaged(p) || adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) {
		return ""
	}
	return p
}

// whyReaders lists, in `targets` order, the configured targets that
// load the root instructions file rel when a session starts. The answer
// is the one lint and `explain --context` measure (projectSessionLoads),
// so a switch of the tool counts: Trae's "Include AGENTS.md", VS Code's
// chat.useAgentsMdFile. Nil when rel is no configured target's entry
// point, or when the readers cannot be worked out.
func whyReaders(rel string, cfg *config.Config, b spec.Bundle) []string {
	// A target that writes rel as its legacy rules file still starts
	// from it. The session loads leave such a file to the adapter, so
	// ask them about the same project without that layout.
	// The Cursor CLI also reads the root CLAUDE.md, which the session
	// loads do not model, so the list would miss a reader.
	if slices.Contains(cfg.Targets, "cursor") && samePath(rel, "CLAUDE.md") {
		return nil
	}
	probe := *cfg
	probe.Outputs = maps.Clone(cfg.Outputs)
	entryPoint := false
	for _, t := range cfg.Targets {
		if !samePath(adapters.EntryPointPath(cfg, t), rel) {
			continue
		}
		entryPoint = true
		if adapters.LegacyRulesFileOwnsEntryPoint(cfg, t) {
			o := probe.Outputs[t]
			o.RulesFile = ""
			probe.Outputs[t] = o
		}
	}
	if !entryPoint {
		return nil
	}
	loads, err := projectSessionLoads(&probe, projectKindSupport(&probe), b)
	if err != nil {
		return nil
	}
	var readers []string
	for _, l := range loads {
		// The file a target starts from, or the root AGENTS.md it loads
		// beside or through that file.
		reads := l.file != "" && samePath(l.file, rel)
		for _, part := range l.parts {
			reads = reads || samePath(rel, "AGENTS.md") && (part.name == "AGENTS.md" || part.name == "AGENTS.md import")
		}
		if reads {
			readers = append(readers, l.target)
		}
	}
	return readers
}

// instructionsSource credits the shared AGNOSTIC_AI.md body: the whole
// file, or one section of it when something else lands there too.
func instructionsSource(shared bool) whySource {
	mode := "full"
	if shared {
		mode = "section"
	}
	return whySource{Kind: "instructions", Name: "AGNOSTIC_AI.md", Path: filepath.ToSlash(adapters.AgnosticEntryPointPath), Mode: mode}
}

// samePath compares two project-relative paths after cleaning, so an
// `outputs.<target>.file: ./docs/GEMINI.md` matches `docs/GEMINI.md`.
func samePath(a, b string) bool {
	return filepath.Clean(filepath.FromSlash(a)) == filepath.Clean(filepath.FromSlash(b))
}

// isSourceFile reports whether rel is a spec file, which sync reads
// rather than writes.
func isSourceFile(rel string, b spec.Bundle) bool {
	relSlash := filepath.ToSlash(rel)
	for _, e := range b.All() {
		if filepath.ToSlash(e.Path) == relSlash {
			return true
		}
	}
	return false
}

// normalizeInputPath returns the absolute path and the project-relative
// path of input. Symlinks in both input and projectRoot are followed, so
// a project reached through a link (macOS /tmp, a linked checkout) still
// yields a clean relative path. The file does not have to exist on disk:
// `why` traces from emitter output regardless.
func normalizeInputPath(input, projectRoot string) (absolute, relative string, err error) {
	if input == "" {
		return "", "", errors.New("why: missing file argument")
	}
	abs, err := filepath.Abs(input)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", input, err)
	}
	abs = resolveSymlinks(abs)
	rootAbs, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", projectRoot, err)
	}
	rootAbs = resolveSymlinks(rootAbs)
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil {
		// Fall back to the user-supplied form when Rel fails (different drives).
		rel = input
	}
	return abs, rel, nil
}

// resolveSymlinks follows every symlink in the absolute path p. When p
// does not exist, it resolves the deepest existing ancestor and re-appends
// the missing tail, so an unsynced file under a linked directory resolves
// the same way as the directory.
func resolveSymlinks(p string) string {
	var tail []string
	for dir := p; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			for _, t := range slices.Backward(tail) {
				resolved = filepath.Join(resolved, t)
			}
			return resolved
		}
		if filepath.Dir(dir) == dir {
			return p
		}
		tail = append(tail, filepath.Base(dir))
	}
}

// whyHintLimit caps how many paths the "did you mean" hint lists.
const whyHintLimit = 5

// findEmittingAdapter runs every registered adapter in capture mode and
// returns the target name plus the captured file matching the user input.
// A match is project-relative path equality, or absolute path equality
// with the symlinks on disk followed, for a file inside the project.
// Among matches, a target listed in cfg.Targets beats an unconfigured
// one, whichever spelling it uses, since several adapters share paths
// (`.agents/skills/` is written by codex, amp, and others). With no
// match the target is empty, and sameName lists the generated files that
// share only the input's file name, as suggestions.
func findEmittingAdapter(rel, abs string, b spec.Bundle, cfg *config.Config) (target string, hit adapters.CapturedFile, sameName []string, err error) {
	type match struct {
		target     string
		file       adapters.CapturedFile
		score      int // 3 = rel match, 2 = abs match, 1 = basename match
		configured bool
	}
	var matches []match
	for _, name := range adapters.Names() {
		adapter, err := adapters.Resolve(name)
		if err != nil {
			continue
		}
		configured := slices.Contains(cfg.Targets, name)
		captured, err := captureEmit(adapter, b, cfg, adapters.DiscardNotes)
		if err != nil {
			if !configured {
				continue
			}
			if !strings.HasPrefix(err.Error(), name+":") {
				err = fmt.Errorf("%s: %w", name, err)
			}
			return "", adapters.CapturedFile{}, nil, err
		}
		for _, f := range captured {
			score := scoreCapturedMatch(f.Path, rel, abs)
			if score > 0 {
				matches = append(matches, match{target: name, file: f, score: score, configured: configured})
			}
		}
	}
	if len(matches) == 0 {
		return "", adapters.CapturedFile{}, nil, nil
	}
	// A match on the file itself (score 2 or 3) beats one on its name.
	// Among matches on the file, a configured target wins, then the
	// closer spelling: a configured tool that writes the file through a
	// link owns it over an unconfigured tool that names the same path.
	// Past that, prefer the first registry entry to keep output
	// deterministic.
	sort.SliceStable(matches, func(i, j int) bool {
		if ei, ej := matches[i].score >= 2, matches[j].score >= 2; ei != ej {
			return ei
		}
		if matches[i].configured != matches[j].configured {
			return matches[i].configured
		}
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].configured != matches[j].configured {
			return matches[i].configured
		}
		return matches[i].target < matches[j].target
	})
	best := matches[0]
	if best.score >= 2 {
		return best.target, best.file, nil, nil
	}
	// Only the file name matched. Suggest the files of configured targets,
	// or of any tool when no configured target writes that name. A path
	// outside the project gets no suggestion.
	if !filepath.IsLocal(rel) {
		return "", adapters.CapturedFile{}, nil, nil
	}
	for _, m := range matches {
		if m.configured == best.configured {
			sameName = append(sameName, filepath.ToSlash(m.file.Path))
		}
	}
	slices.Sort(sameName)
	return "", adapters.CapturedFile{}, slices.Compact(sameName), nil
}

// scoreCapturedMatch ranks how closely a captured path matches the user
// input. Higher is better. Returns 0 for no match.
func scoreCapturedMatch(capturedPath, rel, abs string) int {
	cp := filepath.ToSlash(capturedPath)
	rp := filepath.ToSlash(rel)
	if cp == rp {
		return 3
	}
	capturedAbs, err := filepath.Abs(capturedPath)
	if err == nil && filepath.ToSlash(capturedAbs) == filepath.ToSlash(abs) {
		return 2
	}
	// Two spellings can name one file: through a link inside the project
	// (`.claude` to `tools/claude`), or by letter case on a volume that
	// ignores it. For a file on disk the file system decides. For one
	// that is not written yet, it decides for the nearest folders that
	// exist. A path sync refuses to write through, because
	// a link along it leaves the project or enters a Git folder, is never
	// a match.
	sameName := filepath.Base(cp) == filepath.Base(rp) && filepath.Base(rp) != ""
	if filepath.IsLocal(rel) {
		// Another spelling of an unwritten file keeps the file name, so
		// only a path with the input's name pays for that lookup.
		same := sameFileOnDisk(capturedPath, rel) || sameName && sameUnwrittenFile(capturedPath, rel)
		if same && projectfs.CheckProjectLinks(".", capturedPath, "write", false) == nil {
			return 2
		}
	}
	if sameName {
		return 1
	}
	return 0
}

// sameUnwrittenFile reports whether a and b, which share a file name,
// name one file that is not on disk yet: the folders both end in are
// stripped while their names agree, until a pair exists and is one
// folder on disk.
func sameUnwrittenFile(a, b string) bool {
	for filepath.Base(a) == filepath.Base(b) {
		a, b = filepath.Dir(a), filepath.Dir(b)
		if a == b {
			return false
		}
		if sameFileOnDisk(a, b) {
			return true
		}
		if a == "." || b == "." || a == string(filepath.Separator) || b == string(filepath.Separator) {
			return false
		}
	}
	return false
}

// tracedSources determines which source specs contribute to hit by
// re-rendering the adapter with the bundle minus each entry and watching
// for the captured file to disappear (full ownership) or shrink
// (sectional contribution).
func tracedSources(adapter adapters.Adapter, hit adapters.CapturedFile, b spec.Bundle, cfg *config.Config) ([]whySource, error) {
	var sources []whySource
	for _, e := range b.All() {
		minus, err := captureEmit(adapter, bundleWithout(b, e), cfg, adapters.DiscardNotes)
		if err != nil {
			return nil, err
		}
		var matched *adapters.CapturedFile
		for i := range minus {
			if minus[i].Path == hit.Path {
				matched = &minus[i]
				break
			}
		}
		if matched == nil {
			sources = append(sources, whyEntrySource(e, "full"))
			continue
		}
		if matched.Content != hit.Content {
			sources = append(sources, whyEntrySource(e, "section"))
		}
	}
	sort.SliceStable(sources, func(i, j int) bool {
		if sources[i].Kind != sources[j].Kind {
			return sources[i].Kind < sources[j].Kind
		}
		return sources[i].Name < sources[j].Name
	})
	return sources, nil
}

func whyEntrySource(e spec.Entry, mode string) whySource {
	r := entrySourceRef(e)
	return whySource{Kind: r.Kind, Name: r.Name, Path: r.Path, Mode: mode, Layer: r.Layer, Builtin: r.Builtin}
}

// outputKeysUsed walks the per-target Output struct and returns every
// non-empty `outputs.<target>.<key>` whose value appears as a substring
// of the resolved path. Best-effort: a literal scan, not a re-emit
// comparison.
func outputKeysUsed(cfg *config.Config, target string, hit adapters.CapturedFile) []string {
	o, ok := cfg.Outputs[target]
	if !ok {
		return nil
	}
	var keys []string
	pathSlash := filepath.ToSlash(hit.Path)
	v := reflect.ValueOf(o)
	t := v.Type()
	for i := range v.NumField() {
		f := v.Field(i)
		if !f.CanInterface() {
			continue
		}
		val, ok := reflect.TypeAssert[string](f)
		if !ok || val == "" {
			continue
		}
		valSlash := filepath.ToSlash(val)
		if !strings.Contains(pathSlash, valSlash) {
			continue
		}
		tag := t.Field(i).Tag.Get("yaml")
		key, _, _ := strings.Cut(tag, ",")
		if key == "" {
			key = t.Field(i).Name
		}
		keys = append(keys, fmt.Sprintf("outputs.%s.%s", target, key))
	}
	slices.Sort(keys)
	return keys
}

func lastSyncTimestamp(ledger ledgerSnapshot) *string {
	syncedAt, _ := readSyncState(ledger, nil)
	if ledger.refuseNewer() != nil {
		// A newer ledger's version error can mask a JSON decode error.
		data, err := os.ReadFile(ledger.path)
		if err != nil {
			return nil
		}
		var raw syncStateFile
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil
		}
		syncedAt = &raw.SyncedAt
	}
	if syncedAt == nil || syncedAt.IsZero() {
		return nil
	}
	formatted := syncedAt.UTC().Format(time.RFC3339)
	return &formatted
}

// whyNotAFileError answers for a path inside the project that names no
// file sync could write: a project config file, or a folder. A folder
// gets the files configured targets generate inside it, so the user can
// name one. Returns nil for anything else.
func whyNotAFileError(input, rel string, b spec.Bundle, cfg *config.Config) error {
	if sameFileOnDisk(rel, config.ConfigFileName) || sameFileOnDisk(rel, config.LocalOverrideFileName) {
		return fmt.Errorf("%s is the project config, not a generated file. sync reads it to decide what to write", input)
	}
	if fi, err := os.Stat(rel); err != nil || !fi.IsDir() {
		return nil
	}
	var inside []string
	for _, name := range cfg.Targets {
		paths := []string{managedEntryPoint(cfg, name)}
		if adapter, err := adapters.Resolve(name); err == nil {
			captured, _ := captureEmit(adapter, b, cfg, adapters.DiscardNotes)
			for _, f := range captured {
				paths = append(paths, f.Path)
			}
		}
		for _, p := range paths {
			for dir := filepath.Clean(filepath.FromSlash(p)); p != "" && dir != filepath.Dir(dir); {
				dir = filepath.Dir(dir)
				if sameFileOnDisk(dir, rel) {
					inside = append(inside, filepath.ToSlash(filepath.Clean(filepath.FromSlash(p))))
					break
				}
			}
		}
	}
	if len(inside) == 0 {
		return fmt.Errorf("%s is a directory, and no configured target writes a file inside it. Name a generated file", input)
	}
	slices.Sort(inside)
	return fmt.Errorf("%s is a directory, not a generated file. Name a file in it: %s", input, whyPathList(slices.Compact(inside)))
}

// whyPathList joins paths for an error, capped at whyHintLimit.
func whyPathList(paths []string) string {
	if n := len(paths); n > whyHintLimit {
		return fmt.Sprintf("%s and %d more", strings.Join(paths[:whyHintLimit], ", "), n-whyHintLimit)
	}
	return strings.Join(paths, ", ")
}

// whyNotTrackedError is whyUntrackedError for a path that is not looked
// up on disk.
func whyNotTrackedError(input, projectRoot string, sameName ...string) error {
	return whyUntrackedError(input, "", projectRoot, sameName...)
}

// whyUntrackedError builds the "not tracked" error for rel, a path no
// adapter writes. When no sync has written the state file, it suggests
// running sync first. Otherwise it says what is on disk at a path inside
// the project: nothing, or a file sync does not write. A path outside
// the project is never looked up. sameName, the generated files that
// share the input's file name, are appended as a "did you mean" hint.
func whyUntrackedError(input, rel, projectRoot string, sameName ...string) error {
	if err := unparsableLedger(projectRoot); err != nil {
		return fmt.Errorf("%s: %w. Run `agnostic-ai sync` to rebuild it", input, err)
	}
	hint := ""
	if len(sameName) > 0 {
		hint = fmt.Sprintf(" (did you mean %s?)", whyPathList(sameName))
	}
	if ledgerMissing(projectRoot) {
		return fmt.Errorf("%s: no sync state found at %s. Run `agnostic-ai sync` first%s",
			input, filepath.ToSlash(stateFilePath(projectRoot)), hint)
	}
	const notTracked = "%s: not synced or not tracked by any adapter"
	if !filepath.IsLocal(rel) {
		return fmt.Errorf(notTracked+". Run `agnostic-ai sync` to (re)emit, or check that the path matches an adapter output%s", input, hint)
	}
	fi, err := os.Lstat(filepath.Join(projectRoot, rel))
	switch {
	case err == nil && fi.Mode()&os.ModeSymlink != 0:
		return fmt.Errorf(notTracked+": the path is a link whose target is missing, and no adapter output matches it%s", input, hint)
	case err == nil:
		return fmt.Errorf(notTracked+": the file exists, but no adapter output matches this path. `why` traces generated files only%s", input, hint)
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf(notTracked+": the file does not exist and no adapter output matches this path%s", input, hint)
	}
	return fmt.Errorf(notTracked+": could not check the file on disk (%w), and no adapter output matches this path%s", input, whyStatCause(err), hint)
}

// whyStatCause returns the reason a stat failed without the path, which
// the caller has already printed.
func whyStatCause(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	return err
}

func emitWhyJSON(cmd *cobra.Command, v whyOutput) error {
	if v.Sources == nil {
		v.Sources = []whySource{}
	}
	if v.OutputKeys == nil {
		v.OutputKeys = []string{}
	}
	return writeEscapedJSON(cmd.OutOrStdout(), v)
}

func printWhyText(cmd *cobra.Command, r whyOutput) {
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "%s\n", term.Printable(r.File))
	if others := slices.DeleteFunc(slices.Clone(r.Readers), func(t string) bool { return t == r.Target }); len(others) > 0 {
		_, _ = fmt.Fprintf(out, "  adapter: %s (also read by: %s)\n", r.Target, strings.Join(others, ", "))
	} else if r.Configured {
		_, _ = fmt.Fprintf(out, "  adapter: %s\n", r.Target)
	} else {
		_, _ = fmt.Fprintf(out, "  adapter: %s (not configured)\n", r.Target)
	}
	if len(r.OutputKeys) > 0 {
		_, _ = fmt.Fprintf(out, "  output keys: %s\n", strings.Join(r.OutputKeys, ", "))
	} else {
		_, _ = fmt.Fprintln(out, "  output keys: (adapter defaults)")
	}
	if r.LastSync != nil {
		_, _ = fmt.Fprintf(out, "  last sync: %s\n", *r.LastSync)
	} else {
		_, _ = fmt.Fprintln(out, "  last sync: unknown")
	}
	switch {
	case r.Exists == nil:
		_, _ = fmt.Fprintf(out, "  status: could not check the file on disk (%s)\n", term.Printable(r.existsErr.Error()))
	case *r.Exists:
	case r.BlockedBy != "":
		_, _ = fmt.Fprintln(out, "  status: not written; a folder is at this path, move or remove it first")
	case r.folder:
		_, _ = fmt.Fprintln(out, "  status: not written; a folder is at this path, and the current sync leaves it alone")
	case r.Configured:
		_, _ = fmt.Fprintln(out, "  status: not written; run agnostic-ai sync")
	default:
		_, _ = fmt.Fprintf(out, "  status: not written; sync writes it once a tool that uses this path, such as %s, is in targets\n", r.Target)
	}
	if len(r.Sources) == 0 {
		_, _ = fmt.Fprintln(out, "  sources: (adapter emits this file unconditionally)")
		return
	}
	_, _ = fmt.Fprintln(out, "  sources:")
	for _, s := range r.Sources {
		mode := s.Mode
		if mode == "" {
			mode = "section"
		}
		path := s.Path
		if s.Builtin != nil {
			path = s.Builtin.String()
		}
		_, _ = fmt.Fprintf(out, "    [%s] %s (%s): %s\n", s.Kind, term.Printable(s.Name), term.Printable(path), mode)
	}
}
