package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/copilot"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	gitignoreBlockStart = "# >>> agnostic-ai (managed) >>>"
	gitignoreBlockEnd   = "# <<< agnostic-ai (managed) <<<"
	gitignoreBlockNote  = "# Generated paths. Edit specs, not this block. Run `agnostic-ai sync` to refresh."
	gitignoreBlockHint  = "# Not committed: a fresh clone or `git worktree` lacks these until `agnostic-ai sync` runs (e.g. a post-checkout hook)."
	// gitignoreBlockAllowNote introduces the re-allow (`!`) lines gitignore.allow
	// adds at the end of the block. Those paths are generated but committed, so
	// gitignoreBlockHint's "Not committed" note is wrong for them; this comment
	// scopes that note to the ignored paths listed above it (#1335).
	gitignoreBlockAllowNote = "# Committed although generated (gitignore.allow):"
	backupSuffix            = ".bak"
)

// fixedManagedEntries are the always-ignored agnostic-ai paths that are
// not discovered from sync output: the local-override config, the sync
// state and command lock files, the installed-packs dir, and the project-local spec
// layer (`.agnostic-ai/local/`). They live inside the managed
// block (not as loose lines) so one block owns every agnostic-ai
// gitignore entry: anchored, deduplicated, and refreshed on each write.
//
// Returned in bare (un-anchored) form; buildManagedBlock anchors and
// collapses them with the rest of the block.
func fixedManagedEntries() []string {
	return []string{
		config.LocalOverrideFileName,
		".agnostic-ai/" + projectLockName,
		".agnostic-ai/.sync-state",
		packsDir + "/",
		defaultProjectUser + "/",
	}
}

// looseFixedDuplicates is the set of standalone lines older versions
// wrote outside the managed block for the fixed entries (both the bare
// form `init` emitted and the root-anchored form). The block now owns
// these, so the writer strips any such line found outside it, converging
// projects created before the consolidation (#401).
func looseFixedDuplicates() map[string]struct{} {
	set := make(map[string]struct{}, len(fixedManagedEntries())*2)
	for _, e := range fixedManagedEntries() {
		set[e] = struct{}{}
		set["/"+e] = struct{}{}
	}
	return set
}

// stripLooseFixedDuplicates drops every standalone line matching a fixed
// managed entry (bare or anchored) from text, so a stale loose copy left
// outside the managed block disappears on the next write. Other lines,
// blank lines, and comments are preserved verbatim.
func stripLooseFixedDuplicates(text string) string {
	if text == "" {
		return text
	}
	dups := looseFixedDuplicates()
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if _, ok := dups[strings.TrimSpace(line)]; ok {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// gitignoreHintsForTargets gathers the ignore-only paths every active
// target declares: local artifacts the tool creates that agnostic-ai
// never emits but that must stay out of version control. Riding inside
// the managed block, they survive each sync refresh instead of needing
// hand maintenance (#469). Hints are target-scoped, so a project that
// does not enable the target never sees them. They also cover each file
// that holds the repo store of personal memory once agnostic-ai.local.yaml
// asks for it, listed from the shared config alone, so the block a team
// commits is the same with and without that file (#1936). Each file hint
// carries its backup, since sync writes some of them only in some setups.
func gitignoreHintsForTargets(cfg *config.Config, targets []string) []string {
	var out []string
	for _, t := range targets {
		out = append(out, adapters.GitignoreHintsFor(t, cfg)...)
		out = append(out, adapters.RepoMemoryFiles(cfg, t)...)
	}
	return withBackups(out, nil)
}

// normalizeAndSort converts a slice of filesystem paths to gitignore
// entries: forward slashes, leading `./` trimmed, deduplicated, sorted.
func normalizeAndSort(paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		if n := normalizeGitignorePath(p); n != "" {
			seen[n] = struct{}{}
		}
	}
	return sortedKeys(seen)
}

// normalizeGitignorePath converts a filesystem path to a gitignore entry:
// always forward-slashed, leading "./" stripped, and root-anchored with a
// leading "/". Emitted paths are relative to the project root, so anchoring
// them keeps the pattern from matching a same-named file nested elsewhere
// (e.g. a golden `AGENTS.md` under internal/adapters/*/testdata/). Without
// the anchor an unanchored basename like `.rules` or `CONVENTIONS.md` would
// match at any depth and silently ignore those fixtures.
func normalizeGitignorePath(p string) string {
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "" || p == "." {
		return ""
	}
	return "/" + p
}

// outputDirs are the generated directories a config pins explicitly. The
// two shapes collapse differently: a tool root also holds hand-authored
// files, so collapsing stops one level below it, while a nested per-kind
// dir is generated end to end and collapses at the dir itself. Scopes are
// the project directories specs route output into, which hold the user's
// own files and never collapse.
type outputDirs struct {
	roots  []string
	leaves []string
	scopes []string
	// committed are the root-anchored outputs of a gitignore.commit kind.
	// A directory holding one never collapses, or its rule would hide the
	// committed file.
	committed map[string]struct{}
}

// configuredOutputDirs resolves the output dirs across every configured
// target. Only overrides appear: a target left on its default dir needs
// no entry, since the default is a single segment and the top segment of
// its entries already names it.
func configuredOutputDirs(cfg *config.Config) outputDirs {
	var d outputDirs
	for _, o := range cfg.Outputs {
		d.roots = appendGitignoreDir(d.roots, o.Dir)
		d.leaves = appendGitignoreDir(d.leaves,
			o.RulesDir, o.AgentsDir, o.SkillsDir, o.InstructionsDir,
			o.CommandsDir, o.ChatmodesDir, o.WorkflowsDir, o.AssistantsDir,
			o.MCPDir, o.HooksDir,
		)
	}
	slices.Sort(d.roots)
	slices.Sort(d.leaves)
	return d
}

func appendGitignoreDir(dst []string, dirs ...string) []string {
	for _, dir := range dirs {
		dir = strings.Trim(strings.TrimPrefix(filepath.ToSlash(dir), "./"), "/")
		if dir == "" || dir == "." {
			continue
		}
		dst = append(dst, dir)
	}
	return dst
}

// collapseManagedEntries folds entries that live under a generated output
// subdirectory into a single `/dir/sub/` rule, so the managed block reads
// `/.claude/rules/` instead of one line per emitted file. Collapsing stops at
// the generated subdirectory rather than the tool's output dir, so a
// hand-authored sibling (e.g. `.claude/settings.json`, `.claude/hooks/`) is
// never swallowed by a `/.claude/` ignore (#414). Five kinds of entry are
// kept verbatim so collapsing never ignores a committed file:
//   - root-level files (no directory segment, e.g. `/AGENTS.md`);
//   - files sitting directly under a tool dir (e.g. `/.claude/CLAUDE.md`);
//   - files under a spec's scope directory, a project directory that holds
//     the user's own files (e.g. `/services/api/AGENTS.md`,
//     `/.github/workflows/AGENTS.md`);
//   - files outside any tool dir;
//   - entries under a protected source directory, where tracked specs live
//     alongside generated state (e.g. `/.agnostic-ai/.sync-state`);
//   - entries under a collapse directory that holds, or could hold, a path
//     matching the sync.unmanaged patterns. Such a directory rule would
//     hide the user's file from git, and no `!` line can re-include a file
//     under an excluded directory. The patterns decide, not this run's
//     skips, so a hand-written file no spec renders is covered too.
//
// The tool dir comes from dirs, not from the entry's first path segment:
// a nested `outputs.<target>.dir` such as `vendor/.claude` sits two
// segments deep, and guessing one collapsed the whole tool dir (#846).
//
// Input entries are already root-anchored and sorted (normalizeAndSort).
func collapseManagedEntries(entries []string, dirs outputDirs, protectedTopDirs, unmanaged []string) []string {
	protected := make(map[string]struct{}, len(protectedTopDirs))
	for _, d := range protectedTopDirs {
		protected[d] = struct{}{}
	}
	seen := make(map[string]struct{}, len(entries))
	out := make([]string, 0, len(entries))
	add := func(e string) {
		if _, ok := seen[e]; ok {
			return
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	for _, e := range entries {
		rel := strings.TrimPrefix(e, "/")
		top, _, nested := strings.Cut(rel, "/")
		if !nested {
			add(e) // root-level file: nothing to collapse into
			continue
		}
		if _, isProtected := protected[top]; isProtected {
			add(e) // source dir: keep the precise file
			continue
		}
		dir := collapseDirFor(rel, dirs)
		if dir == "" {
			add(e) // directly under a tool dir, in a scope, or outside: keep precise
			continue
		}
		if config.MatchUnmanagedDir(unmanaged, dir) || holdsCommitted(dirs.committed, "/"+dir) {
			add(e) // may hold a user-owned or committed file: keep the precise file
			continue
		}
		add("/" + dir + "/")
	}
	slices.Sort(out)
	return out
}

// collapseDirFor returns the directory rel collapses into, or "" when rel
// must stay listed precisely because it sits directly under its tool dir,
// under a scope directory, or outside every tool dir.
func collapseDirFor(rel string, dirs outputDirs) string {
	// A scope is a project directory, even one inside a tool dir such as
	// `.github/workflows`, so ignoring it hides the user's new files from
	// git (#1264, #1304). Only a generated dir configured inside the scope
	// still collapses.
	scope := deepestDirPrefix(dirs.scopes, rel)
	// A one-segment per-kind dir (`rules-dir: .clinerules`) is also the tool
	// dir a user drops hand-written files into, so only a nested one is
	// generated end to end and safe to collapse at.
	if leaf := deepestDirPrefix(dirs.leaves, rel); leaf != "" && strings.Contains(leaf, "/") && len(leaf) > len(scope) {
		return leaf
	}
	root := deepestDirPrefix(dirs.roots, rel)
	if scope != "" && len(scope) >= len(root) {
		return ""
	}
	if root == "" {
		// Every default tool dir is a dot-dir, so any other first segment
		// is a project directory.
		root, _, _ = strings.Cut(rel, "/")
		if !strings.HasPrefix(root, ".") {
			return ""
		}
	}
	sub, _, nested := strings.Cut(strings.TrimPrefix(rel, root+"/"), "/")
	if !nested || sub == "" {
		return ""
	}
	return root + "/" + sub
}

// deepestDirPrefix returns the longest dir in dirs that strictly contains
// rel, "" when none does. Longest wins so a per-kind dir nested inside a
// tool dir is matched by the dir that actually generated the entry.
func deepestDirPrefix(dirs []string, rel string) string {
	best := ""
	for _, d := range dirs {
		if len(d) > len(best) && strings.HasPrefix(rel, d+"/") {
			best = d
		}
	}
	return best
}

// protectedSourceTopDirs returns the top-level directory of every spec
// source plus the `.agnostic-ai` layer root. collapseManagedEntries leaves
// entries under these untouched so a tracked spec is never swallowed by a
// directory-wide ignore.
func protectedSourceTopDirs(cfg *config.Config) []string {
	set := map[string]struct{}{".agnostic-ai": {}}
	for _, s := range []string{
		cfg.Sources.Agents, cfg.Sources.Skills, cfg.Sources.Rules,
		cfg.Sources.Hooks, cfg.Sources.MCPs, cfg.Sources.Commands,
		cfg.Sources.Settings, cfg.Sources.Reviews, cfg.Sources.Environments,
		cfg.Sources.Ignore,
	} {
		if top := gitignoreTopSegment(s); top != "" {
			set[top] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

func gitignoreTopSegment(p string) string {
	p = strings.TrimPrefix(filepath.ToSlash(p), "./")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return ""
	}
	if i := strings.Index(p, "/"); i >= 0 {
		return p[:i]
	}
	return p
}

// holdsCommitted reports whether the root-anchored entry is a committed
// output or a directory above one.
func holdsCommitted(committed map[string]struct{}, entry string) bool {
	if _, ok := committed[entry]; ok {
		return true
	}
	prefix := strings.TrimSuffix(entry, "/") + "/"
	for c := range committed {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// syncManagedBlock builds the managed block for a sync over targets from
// the paths it recorded: each target's ignore-only hints join the
// entries, spec scopes stay visible, and every output of a
// gitignore.commit kind is left out. Hints, scopes, and commit kinds
// cover every configured target too, so a sync of a subset writes the
// block a full sync would.
//
// The outputs of the configured targets a sync leaves out come from the
// ledger, which recorded carries. Those targets render in memory for
// theirs when there is no ledger, as in a fresh clone, or when the block
// would drop a line the file lists. The ledger then lacks their outputs:
// the sync that started it left them out, or a pull added their specs.
func syncManagedBlock(root string, cfg *config.Config, renders *targetRenders, targets, recorded []string, noLedger bool) ([]string, error) {
	b := renders.b
	blockTargets := slices.Clone(targets)
	var leftOut []string
	for _, target := range cfg.Targets {
		if !slices.Contains(blockTargets, target) {
			blockTargets = append(blockTargets, target)
			leftOut = append(leftOut, target)
		}
	}
	committed, err := committedOutputs(cfg, b, blockTargets, renders.sess.ProjectFileAccess())
	if err != nil {
		return nil, fmt.Errorf("gitignore.commit: %w", err)
	}
	if slices.Contains(blockTargets, "copilot") {
		if committed == nil {
			committed = map[string]struct{}{}
		}
		committed[normalizeGitignorePath(copilot.NativeSetupStepsPath)] = struct{}{}
		if path := copilot.SetupStepsPath(cfg); !filepath.IsAbs(path) {
			committed[normalizeGitignorePath(path)] = struct{}{}
		}
	}
	entries := append(withBackups(recorded, committed), gitignoreHintsForTargets(cfg, blockTargets)...)
	scopes := specScopes(b, blockTargets)
	block := buildManagedBlockCommitting(cfg, entries, scopes, committed)
	if len(leftOut) > 0 && (noLedger || dropsListedEntries(root, cfg, block)) {
		entries = append(entries, withBackups(renderedOutputs(cfg, renders, leftOut), committed)...)
		block = buildManagedBlockCommitting(cfg, entries, scopes, committed)
	}
	return block, nil
}

// withBackups adds the `<path>.bak` that `sync --backup` and
// `doctor --fix --backup` keep beside each ignored output file, so a copy
// of a private file is never committed. Listing it per output keeps the
// block the same whether or not this checkout made a backup.
func withBackups(outputs []string, committed map[string]struct{}) []string {
	out := slices.Clone(outputs)
	for _, p := range dropTrackedEntries(outputs) {
		e := normalizeGitignorePath(p)
		if strings.HasSuffix(e, "/") || strings.HasSuffix(e, backupSuffix) || holdsCommitted(committed, e) {
			continue
		}
		// A linked output, such as a shared skill folder, is never backed up.
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		out = append(out, p+backupSuffix)
	}
	return out
}

// renderedOutputs returns the paths targets produce, rendered in memory:
// each adapter's files and its entry point. Cleanup writes are carried by
// the sync ledger and do not establish that the current sources own a path.
// A target that fails to resolve or render is skipped.
func renderedOutputs(cfg *config.Config, renders *targetRenders, targets []string) []string {
	var out []string
	for _, t := range targets {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue
		}
		render := renders.captureQuiet(adapter, cfg)
		if render.err != nil {
			continue
		}
		for _, f := range render.files {
			if !f.CleanupOnly {
				out = append(out, f.Path)
			}
		}
		if path := adapters.EntryPointPath(cfg, t); path != "" && !cfg.IsUnmanaged(path) {
			out = append(out, path)
		}
	}
	return out
}

// dropsListedEntries reports whether block leaves out a line the managed
// block in the gitignore file lists.
func dropsListedEntries(root string, cfg *config.Config, block []string) bool {
	data, err := projectfs.ReadBounded(filepath.Join(root, gitignoreRel(cfg)))
	if err != nil {
		return false
	}
	for _, e := range managedBlockLines(string(data)) {
		if !slices.Contains(block, e) {
			return true
		}
	}
	return false
}

// managedBlockLines returns the entries the managed block in content
// lists, without its comments and blank lines.
func managedBlockLines(content string) []string {
	_, body, found := strings.Cut(content, gitignoreBlockStart)
	if !found {
		return nil
	}
	body, _, found = strings.Cut(body, gitignoreBlockEnd)
	if !found {
		return nil
	}
	var out []string
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

func trackedIgnoreCandidates(cfg *config.Config, outputs []string) []string {
	if cfg.Gitignore.IgnoreWorktreeInclude && cfg.Gitignore.WorktreeIncludeEnabled() && slices.Contains(cfg.Targets, "claude") {
		return append(slices.Clone(outputs), worktreeIncludeFile)
	}
	return outputs
}

// buildManagedBlock assembles the managed-block lines: collapsed,
// root-anchored ignores first, then the configured re-allow exceptions as
// `!`-prefixed lines. Allows are emitted last so they override any broader
// ignore above them, letting a project keep a tracked fixture (e.g.
// `internal/adapters/**/testdata/**`) without hand-editing the block (#388).
func buildManagedBlock(cfg *config.Config, entries, scopes []string) []string {
	return buildManagedBlockCommitting(cfg, entries, scopes, nil)
}

// buildManagedBlockCommitting is buildManagedBlock that leaves out every
// entry in committed, and every directory entry above one.
func buildManagedBlockCommitting(cfg *config.Config, entries, scopes []string, committed map[string]struct{}) []string {
	if cfg.Gitignore.IgnoreWorktreeInclude && cfg.Gitignore.WorktreeIncludeEnabled() && slices.Contains(cfg.Targets, "claude") {
		entries = append(slices.Clone(entries), worktreeIncludeFile)
	}
	var ignored []string
	for _, e := range normalizeAndSort(append(fixedManagedEntries(), dropTrackedEntries(entries)...)) {
		if !holdsCommitted(committed, e) {
			ignored = append(ignored, e)
		}
	}
	dirs := configuredOutputDirs(cfg)
	dirs.scopes = appendGitignoreDir(nil, scopes...)
	dirs.committed = committed
	block := collapseManagedEntries(ignored, dirs, protectedSourceTopDirs(cfg), cfg.Sync.Unmanaged)
	return append(block, normalizeAllowEntries(cfg.Gitignore.Allow)...)
}

// committedOutputs returns the root-anchored paths the gitignore.commit
// kinds write across targets, nil when none is listed. Each kind's paths
// come from running every target's adapter in capture mode on a bundle
// holding only that kind's specs, so the classification follows each
// adapter's real layout, overrides included. A capture with no specs is
// the baseline: a kind claims a path only when its capture writes it and
// the baseline does not, or writes other bytes there. Output the config
// or an overlay drives alone belongs to no kind and stays ignored. A file
// several kinds change, such as a settings file that registers hooks and
// MCP servers, is committed when any of them is listed. Instructions also
// claim every target's entry-point file and shared-instructions mirror,
// which render the instructions body rather than a spec.
func committedOutputs(cfg *config.Config, b spec.Bundle, targets []string, files projectfs.Access) (map[string]struct{}, error) {
	if len(cfg.Gitignore.Commit) == 0 {
		return nil, nil
	}
	committed := map[string]struct{}{}
	add := func(p string) {
		if n := normalizeGitignorePath(p); n != "" && !filepath.IsAbs(p) {
			committed[n] = struct{}{}
		}
	}
	sess := newProjectPredictingSession()
	sess.SetProjectFileAccess(files)
	for _, t := range targets {
		adapter, err := adapters.Resolve(t)
		if err != nil {
			continue // sync already reported the unknown target
		}
		baseline, err := captureAdapterFiles(sess, adapter, spec.Bundle{}.WithSharedOnlyKindsFrom(b), cfg)
		if err != nil {
			return nil, adapters.TargetError(t, err)
		}
		unchanged := make(map[string]string, len(baseline))
		for _, f := range baseline {
			unchanged[f.Path] = f.Content
		}
		for _, kind := range cfg.Gitignore.CommitKinds(t) {
			if kind == config.GitignoreInstructions {
				add(adapters.EntryPointPath(cfg, t))
				add(adapters.SharedInstructionsMirror(t))
			}
			shared := b.WithoutLocal([]string{kind}, cfg.Models)
			files, err := captureAdapterFiles(sess, adapter, bundleOfKind(shared, kind, t), cfg)
			if err != nil {
				return nil, fmt.Errorf("%s: %s: %w", kind, t, err)
			}
			for _, f := range files {
				if content, ok := unchanged[f.Path]; !ok || content != f.Content {
					add(f.Path)
				}
			}
		}
	}
	return committed, nil
}

// settingsDrivenTargets take the reviewer for their review file, and the
// selected environment for their environment file, from the settings specs'
// x-<target> block, so neither file renders without them.
var settingsDrivenTargets = map[string]bool{"ellipsis": true}

// bundleOfKind returns b with only the specs of one gitignore.commit kind,
// plus the settings a target needs to render that kind.
func bundleOfKind(b spec.Bundle, kind, target string) spec.Bundle {
	var only spec.Bundle
	switch kind {
	case config.GitignoreInstructions:
		only.Rules = b.Rules
	case "agents":
		only.Agents = b.Agents
	case "skills":
		only.Skills = b.Skills
	case "commands":
		only.Commands = b.Commands
	case "hooks":
		only.Hooks = b.Hooks
	case "mcps":
		only.MCPs = b.MCPs
		if settingsDrivenTargets[target] {
			only.Settings = b.Settings
		}
	case "settings":
		only.Settings = b.Settings
	case "reviews":
		only.Reviews = b.Reviews
		if settingsDrivenTargets[target] {
			only.Settings = b.Settings
		}
	case "environments":
		only.Environments = b.Environments
		if settingsDrivenTargets[target] {
			only.Settings = b.Settings
		}
	case "ignores":
		only.Ignores = b.Ignores
	}
	return only.WithSharedOnlyKindsFrom(b)
}

// specScopes returns every directory a spec routes output into, as each
// target resolves its frontmatter, so the managed block keeps those
// project directories visible.
func specScopes(b spec.Bundle, targets []string) []string {
	seen := map[string]struct{}{}
	for _, e := range b.All() {
		for _, t := range targets {
			resolved := e
			resolved.Meta = adapters.ResolveMeta(e.Meta, t)
			if scope, err := spec.RuleScope(resolved); err == nil && scope != "" {
				seen[scope] = struct{}{}
			}
		}
	}
	return sortedKeys(seen)
}

// dropTrackedEntries removes AGNOSTIC_AI.md from the recorded emissions, and
// the output manifest with it.
//
// The first sync in a fresh project writes it and records it like any other
// emission; later syncs read it from disk and skip the write, so it is absent
// from the second run's entries. That alone made the first .gitignore differ
// from every later one. The real damage is that it is a source file, the
// shared instruction body every target's entry point renders from, so
// `init && sync && git add -A && git commit` silently left it out of the
// repository (#580).
//
// The manifest is committed too, and reaches the entries two ways: a sync of
// some targets, or one whose orphan sweep failed, records every path in the
// ledger, which lists it, and sync --json records its write.
//
// Neither can be handled by protectedSourceTopDirs: that guards against
// collapsing entries into a directory-wide ignore, and `.agnostic-ai` legitimately
// holds runtime files and local layers that must stay listed.
func dropTrackedEntries(entries []string) []string {
	tracked := []string{
		normalizeGitignorePath(adapters.AgnosticEntryPointPath),
		normalizeGitignorePath(outputManifestPath),
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if slices.Contains(tracked, normalizeGitignorePath(e)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// normalizeAllowEntries turns the configured allow patterns into `!`-prefixed
// gitignore lines: forward slashes, leading `./` and `!` trimmed before the
// canonical `!` is re-added, blanks dropped, deduplicated, sorted. Patterns
// are gitignore globs and stay unanchored so a re-allow like `**/AGENTS.md`
// keeps matching at any depth.
func normalizeAllowEntries(patterns []string) []string {
	seen := make(map[string]struct{}, len(patterns))
	for _, p := range patterns {
		p = strings.TrimSpace(filepath.ToSlash(p))
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimPrefix(p, "!")
		if p == "" {
			continue
		}
		seen["!"+p] = struct{}{}
	}
	return sortedKeys(seen)
}

func ensureManagedGitignore(root string) error {
	return ensureManagedGitignoreWithAccess(root, projectfs.Access{})
}

func ensureManagedGitignoreWithAccess(root string, files projectfs.Access) error {
	path := filepath.Join(root, ".gitignore")
	data, err := projectfs.ReadBoundedWithAccess(path, files)
	if projectfs.NamesFile(err) {
		return projectfs.ReadError(path, err)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read runtime ignores: %w", err)
	}
	if err := validateManagedBlock(path, string(data)); err != nil {
		return err
	}
	content := withRuntimeIgnores(string(data))
	if content == string(data) {
		return nil
	}
	if err := files.CheckProjectLinks(root, path, "write", false); err != nil {
		return err
	}
	if err := adapters.RefuseWriteOutsideCopyWithWriter(path, files.Writer); err != nil {
		return err
	}
	if err := files.Writer.Write(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write runtime ignores: %w", err)
	}
	return nil
}

// withRuntimeIgnores returns the root .gitignore content with the fixed
// runtime entries, such as the project lock, listed in the managed block.
func withRuntimeIgnores(content string) string {
	start := strings.Index(content, gitignoreBlockStart)
	if start >= 0 && !strings.Contains(content[start:], gitignoreBlockEnd) {
		return content
	}
	if start < 0 {
		return replaceManagedBlock(stripLooseFixedDuplicates(content), buildManagedBlock(&config.Config{}, nil, nil))
	}
	listed := normalizeAndSort(managedBlockLines(content))
	var missing []string
	for _, entry := range normalizeAndSort(fixedManagedEntries()) {
		if !slices.Contains(listed, entry) {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return content
	}
	start += len(gitignoreBlockStart)
	end := strings.Index(content[start:], gitignoreBlockEnd)
	if end < 0 {
		return strings.TrimRight(content, "\n") + "\n" + strings.Join(missing, "\n") + "\n"
	}
	end += start
	// The entries join the block's own lines, which this leaves as they are.
	crlf, lf, _ := countLineEndings(content[start-len(gitignoreBlockStart) : end])
	nl := majorityLineEnding(crlf, lf)
	return content[:end] + strings.Join(missing, nl) + nl + content[end:]
}

// updateGitignore rewrites the managed block in `<root>/.gitignore` (or
// root-joined cfg.Gitignore.Path) with the provided entries. Lines
// outside the block are preserved, except stale loose copies of the
// fixed entries, which are stripped so the block becomes their single
// home. The file is created if missing. An empty entries list removes
// the block.
func updateGitignore(root string, cfg *config.Config, entries []string) error {
	return updateGitignoreWithAccess(root, cfg, entries, projectfs.Access{})
}

func updateGitignoreWithAccess(root string, cfg *config.Config, entries []string, files projectfs.Access) error {
	_, _, err := writeGitignoreBlockWithAccess(root, cfg, entries, files)
	return err
}

// gitignoreRel is the project-relative path of the gitignore file sync
// writes the managed block to.
func gitignoreRel(cfg *config.Config) string {
	if cfg.Gitignore.Path != "" {
		return cfg.Gitignore.Path
	}
	return ".gitignore"
}

// writeGitignoreBlockWithAccess is updateGitignore that also returns the file's
// project-relative path and whether its bytes changed.
func writeGitignoreBlockWithAccess(root string, cfg *config.Config, entries []string, files projectfs.Access) (rel string, changed bool, err error) {
	rel = gitignoreRel(cfg)
	path := filepath.Join(root, rel)
	existing, updated, err := plannedIgnoreFileWithAccess(path, func(existing string) string {
		return replaceManagedBlock(stripLooseFixedDuplicates(existing), entries)
	}, files)
	if err != nil || updated == existing {
		return rel, false, err
	}
	if err := files.CheckProjectLinks(root, path, "write", false); err != nil {
		return rel, false, err
	}
	if err := adapters.RefuseWriteOutsideCopyWithWriter(path, files.Writer); err != nil {
		return rel, false, err
	}
	if err := files.Writer.Write(path, []byte(updated), 0o644); err != nil {
		return rel, false, err
	}
	return rel, true, nil
}

// worktreeIncludeFile is where Claude Code reads the gitignored files to
// copy into a new worktree, in gitignore syntax, from the main checkout.
const worktreeIncludeFile = ".worktreeinclude"

const (
	worktreeIncludeHint      = "# Copied into each Claude Code worktree: the gitignored paths sync writes, and the local layer it reads."
	worktreeIncludeAllowNote = "# Not copied into worktrees:"
)

// writeWorktreeInclude mirrors the managed gitignore block into
// `.worktreeinclude` when claude is a target, so a CLI, subagent, or
// Desktop worktree starts with the outputs and the local layer the main
// checkout holds instead of a bare checkout. Claude Code copies only
// files that are gitignored, so committed outputs are never duplicated.
// Otherwise it removes a block an earlier sync wrote and never creates
// the file.
func writeWorktreeInclude(root string, cfg *config.Config, block []string) (changed bool, err error) {
	return writeWorktreeIncludeWithAccess(root, cfg, block, projectfs.Access{})
}

func writeWorktreeIncludeWithAccess(root string, cfg *config.Config, block []string, files projectfs.Access) (changed bool, err error) {
	path := filepath.Join(root, worktreeIncludeFile)
	existing, updated, err := plannedIgnoreFileWithAccess(path, func(existing string) string {
		return renderWorktreeInclude(existing, cfg, block)
	}, files)
	if err != nil || updated == existing {
		return false, err
	}
	if err := files.CheckProjectLinks(root, path, "write", false); err != nil {
		return false, err
	}
	if err := adapters.RefuseWriteOutsideCopyWithWriter(path, files.Writer); err != nil {
		return false, err
	}
	if strings.TrimSpace(updated) == "" {
		return true, files.Writer.Remove(path)
	}
	if err := files.Writer.Write(path, []byte(updated), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// plannedIgnoreFile returns the managed ignore file at path as it is and
// as render would leave it, writing nothing.
func plannedIgnoreFile(path string, render func(existing string) string) (existing, updated string, err error) {
	return plannedIgnoreFileWithAccess(path, render, projectfs.Access{})
}

func plannedIgnoreFileWithAccess(path string, render func(existing string) string, files projectfs.Access) (existing, updated string, err error) {
	data, err := projectfs.ReadBoundedWithAccess(path, files)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	if err := validateManagedBlock(path, string(data)); err != nil {
		return "", "", err
	}
	return string(data), render(string(data)), nil
}

func renderWorktreeInclude(existing string, cfg *config.Config, block []string) string {
	if !cfg.Gitignore.WorktreeIncludeEnabled() || !slices.Contains(cfg.Targets, "claude") {
		if !strings.Contains(existing, gitignoreBlockStart) {
			return existing
		}
		block = nil
	}
	claudeDir := cfg.Outputs["claude"].Dir
	if claudeDir == "" {
		claudeDir = ".claude"
	}
	excluded := normalizeAndSort([]string{filepath.Join(claudeDir, "worktrees") + "/", filepath.Join(claudeDir, "scheduled_tasks.lock")})
	var entries, exclusions []string
	for _, e := range block {
		// Each worktree starts with its own ledger and runtime files.
		// A backup belongs to the checkout that made it.
		if e == "/.agnostic-ai/.sync-state" || e == "/.agnostic-ai/"+projectLockName || slices.Contains(excluded, e) || strings.HasSuffix(e, backupSuffix) {
			continue
		}
		entries = append(entries, e)
		if strings.HasSuffix(e, "/") && !strings.HasPrefix(e, "!") {
			for _, path := range excluded {
				if strings.HasPrefix(path, e) && !slices.Contains(exclusions, "!"+path) {
					exclusions = append(exclusions, "!"+path)
				}
			}
		}
	}
	entries = append(entries, exclusions...)
	return replaceRenderedBlock(existing, renderBlockWith(entries, worktreeIncludeHint, worktreeIncludeAllowNote))
}

// priorFile is the state restoreFiles puts back at path after a failed
// sync: content, or no file when absent.
type priorFile struct {
	path    string
	content []byte
	absent  bool
	// restore, when set, puts the file back in place of content.
	restore func() error
}

// priorIgnoreFiles saves the gitignore file, .worktreeinclude, and the
// project's info/exclude block before sync writes them, so a sync that fails afterwards
// can put them back with restoreFiles. A file it cannot read is left
// out, since its writer fails on the same read.
func priorIgnoreFiles(root string, cfg *config.Config) []priorFile {
	return priorIgnoreFilesWithAccess(root, cfg, projectfs.Access{})
}

func priorIgnoreFilesWithAccess(root string, cfg *config.Config, files projectfs.Access) []priorFile {
	out := priorPersonalExcludes(root, files)
	for _, rel := range []string{gitignoreRel(cfg), worktreeIncludeFile} {
		path := filepath.Join(root, rel)
		data, err := projectfs.ReadBoundedWithAccess(path, files)
		switch {
		case err == nil:
			out = append(out, priorFile{path: path, content: data})
		case errors.Is(err, fs.ErrNotExist):
			out = append(out, priorFile{path: path, absent: true})
		}
	}
	return out
}

// widenIgnores returns files with the gitignore file at path set to list
// every ignore of the block it held and of block, for a failed sync that
// keeps the outputs it wrote and puts back the orphans it swept. The `!`
// lines come from block alone, as the config it was built from asks.
func widenIgnores(files []priorFile, path string, block []string) []priorFile {
	out := slices.Clone(files)
	for i, f := range out {
		if f.path != path {
			continue
		}
		if validateManagedBlock(path, string(f.content)) != nil {
			continue
		}
		var ignores, allows []string
		for _, e := range managedBlockLines(string(f.content)) {
			if !strings.HasPrefix(e, "!") {
				ignores = append(ignores, e)
			}
		}
		for _, e := range block {
			switch {
			case strings.HasPrefix(e, "!"):
				allows = append(allows, e)
			case !slices.Contains(ignores, e):
				ignores = append(ignores, e)
			}
		}
		slices.Sort(ignores)
		content := replaceManagedBlock(stripLooseFixedDuplicates(string(f.content)), append(ignores, allows...))
		out[i] = priorFile{path: path, content: []byte(content)}
	}
	return out
}

// restoreFiles writes back the bytes each file held and removes the ones
// that did not exist. A file that still holds its bytes is left alone.
func restoreFiles(files []priorFile) error {
	return restoreFilesWithAccess(files, projectfs.Access{})
}

func restoreFilesWithAccess(files []priorFile, access projectfs.Access) error {
	var errs []error
	for _, f := range files {
		if f.restore != nil {
			if err := f.restore(); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err := adapters.RefuseWriteOutsideCopyWithWriter(f.path, access.Writer); err != nil {
			errs = append(errs, err)
			continue
		}
		if f.absent {
			if err := access.Writer.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		if data, err := projectfs.ReadBoundedWithAccess(f.path, access); err == nil && bytes.Equal(data, f.content) {
			continue
		}
		if err := access.Writer.Write(f.path, f.content, 0o644); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// replaceManagedBlock returns content with the agnostic-ai managed block
// rewritten to list entries. If entries is empty, the block is removed.
// If no prior block exists, a new one is appended (with a leading blank
// line when the file is non-empty).
func replaceManagedBlock(content string, entries []string) string {
	return replaceRenderedBlock(content, renderBlock(entries))
}

func validateManagedBlock(path, content string) error {
	start := strings.Index(content, gitignoreBlockStart)
	if start >= 0 && !strings.Contains(content[start:], gitignoreBlockEnd) {
		return fmt.Errorf("%s: restore missing managed block end marker %q", path, gitignoreBlockEnd)
	}
	return nil
}

// managedBlockLineEnding is the line ending the managed block in content
// takes: CRLF when more lines outside the block end in CRLF than in LF.
// Only non-blank lines whose one CR ends them vote; blank lines beside the
// block are sync's own. With no vote, a line outside with another CR means
// LF; otherwise a lone CR line right after the end marker means CRLF, and
// else the block's own lines vote.
func managedBlockLineEnding(content string) string {
	outside, block, rest := content, "", ""
	if start := strings.Index(content, gitignoreBlockStart); start >= 0 {
		if end := strings.Index(content[start:], gitignoreBlockEnd); end >= 0 {
			end += start + len(gitignoreBlockEnd)
			outside, block, rest = content[:start]+content[end:], content[start:end], content[end:]
		}
	}
	if crlf, lf, bareCR := countLineEndings(outside); crlf+lf > 0 {
		return majorityLineEnding(crlf, lf)
	} else if bareCR > 0 {
		return "\n"
	}
	if strings.HasPrefix(rest, "\n\r\n") {
		return "\r\n"
	}
	crlf, lf, _ := countLineEndings(block)
	return majorityLineEnding(crlf, lf)
}

func majorityLineEnding(crlf, lf int) string {
	if crlf > lf {
		return "\r\n"
	}
	return "\n"
}

// countLineEndings counts the non-blank lines of text that end in CRLF,
// that end in LF, and that hold any other CR, such as the old macOS
// `Icon\r\r` entry or a file with CR-only endings.
func countLineEndings(text string) (crlf, lf, bareCR int) {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		terminated := i < len(lines)-1
		body := line
		if terminated {
			body = strings.TrimSuffix(line, "\r")
		}
		switch {
		case strings.Contains(body, "\r"):
			bareCR++
		case !terminated:
		case body != line:
			crlf++
		default:
			lf++
		}
	}
	return crlf, lf, bareCR
}

// replaceRenderedBlock is replaceManagedBlock for a block already
// rendered, "" to remove it. The block takes the file's line ending; see
// managedBlockLineEnding.
func replaceRenderedBlock(content, newBlock string) string {
	nl := managedBlockLineEnding(content)
	startIdx := strings.Index(content, gitignoreBlockStart)
	if startIdx >= 0 {
		endIdx := strings.Index(content[startIdx:], gitignoreBlockEnd)
		if endIdx < 0 {
			return content
		}
		endIdx += startIdx + len(gitignoreBlockEnd)
		before, beforeEnd := trimLineBreaksRight(content[:startIdx], nl)
		after := trimLineBreaksLeft(content[endIdx:], nl)
		if newBlock == "" {
			if before != "" && after != "" {
				return before + beforeEnd + nl + after
			}
			if before != "" {
				return before + beforeEnd
			}
			return after
		}
		joined := strings.ReplaceAll(newBlock, "\n", nl)
		if startIdx > 0 {
			joined = before + beforeEnd + nl + joined
		}
		if after != "" {
			return joined + nl + after
		}
		return joined + nl
	}

	if newBlock == "" {
		return content
	}
	newBlock = strings.ReplaceAll(newBlock, "\n", nl)
	if content == "" {
		return newBlock + nl
	}
	before, beforeEnd := trimLineBreaksRight(content, nl)
	return before + beforeEnd + nl + newBlock + nl
}

// trimLineBreaksRight drops the line breaks that end s and returns the
// one that ended its last line, nl when there was none. In the CRLF style
// a break is CRLF or LF; in the LF style only LF.
func trimLineBreaksRight(s, nl string) (trimmed, lastEnd string) {
	lastEnd = nl
	if nl == "\n" {
		return strings.TrimRight(s, "\n"), lastEnd
	}
	for {
		switch {
		case strings.HasSuffix(s, "\r\n"):
			s, lastEnd = s[:len(s)-2], "\r\n"
		case strings.HasSuffix(s, "\n"):
			s, lastEnd = s[:len(s)-1], "\n"
		default:
			return s, lastEnd
		}
	}
}

// trimLineBreaksLeft drops the line breaks that start s, as
// trimLineBreaksRight does at its end.
func trimLineBreaksLeft(s, nl string) string {
	if nl == "\n" {
		return strings.TrimLeft(s, "\n")
	}
	for {
		switch {
		case strings.HasPrefix(s, "\r\n"):
			s = s[2:]
		case strings.HasPrefix(s, "\n"):
			s = s[1:]
		default:
			return s
		}
	}
}

func renderBlock(entries []string) string {
	return renderBlockWith(entries, gitignoreBlockHint, gitignoreBlockAllowNote)
}

// renderBlockWith is renderBlock with the file's own hint line and note
// above the `!` lines.
func renderBlockWith(entries []string, hint, allowNote string) string {
	if len(entries) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(gitignoreBlockStart)
	sb.WriteString("\n")
	sb.WriteString(gitignoreBlockNote)
	sb.WriteString("\n")
	sb.WriteString(hint)
	sb.WriteString("\n")
	notedAllow := false
	for _, e := range entries {
		// Entries are ignores first, then `!`-prefixed re-allow lines
		// (buildManagedBlock appends them last), so the first `!` line
		// marks where the committed exceptions start.
		if !notedAllow && strings.HasPrefix(e, "!") {
			sb.WriteString(allowNote)
			sb.WriteString("\n")
			notedAllow = true
		}
		sb.WriteString(e)
		sb.WriteString("\n")
	}
	sb.WriteString(gitignoreBlockEnd)
	return sb.String()
}
