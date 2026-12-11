package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const (
	// claudeDir is the per-project Claude Code config directory.
	claudeDir = ".claude"
	// claudeMainFile is the project-root Claude Code instructions file.
	claudeMainFile = "CLAUDE.md"
	// claudeAgentsMainFile is the shared cross-tool instructions file
	// Claude Code falls back to. Since v2.1.277 a session with no
	// CLAUDE.md at or above the working directory reads AGENTS.md and
	// .claude/AGENTS.md instead, so in that repo shape this file, not
	// CLAUDE.md, is what the user's session is actually loading.
	claudeAgentsMainFile = "AGENTS.md"
	// agnosticMainFile is the CLI-agnostic instructions file. Lives
	// under the managed .agnostic-ai/ directory and holds a verbatim
	// copy of the source CLI's top-level instructions (CLAUDE.md,
	// AGENTS.md, GEMINI.md, etc.). Keeping it out of the project root
	// avoids cluttering hand-authored files.
	agnosticMainFile = ".agnostic-ai/AGNOSTIC_AI.md"
)

type importCounts struct{ rules, agents, skills, hooks, mcps, commands int }

// importFromClaude reads existing Claude Code config (CLAUDE.md and
// .claude/) under root and writes specs into the configured source
// directories.
func (im importer) importFromClaude(root string, src config.Sources, layout claudeLayout) error {
	if err := im.mkdirAllSources(root, src.Rules, src.Agents, src.Skills, src.Hooks, src.MCPs, src.Commands); err != nil {
		return err
	}

	original := im
	im = im.withClaudeWrites()
	c := importCounts{}
	var err error
	var nestedLeftBehind []importedNestedClaudeFile
	c.rules, nestedLeftBehind, err = im.importClaudeRules(root, im.importSourcePath(root, src.Rules), src, layout)
	if err != nil {
		return err
	}
	if c.agents, err = im.importClaudeAgents(root, im.importSourcePath(root, src.Agents), layout); err != nil {
		return err
	}
	skillRefs := map[string]string{}
	if c.skills, err = im.importClaudeSkills(root, im.importSourcePath(root, src.Skills), layout, skillRefs); err != nil {
		return err
	}
	if c.hooks, err = im.importClaudeHooks(root, im.importSourcePath(root, src.Hooks)); err != nil {
		return err
	}
	if err := im.captureHookScripts(root, "claude"); err != nil {
		return err
	}
	mainResult, mainSrc, promotedNested, err := im.mirrorClaudeMainFile(root)
	if err != nil {
		return err
	}
	// When the nested .claude/CLAUDE.md is promoted to the shared body,
	// do not also capture it as a claude-private helper overlay: that
	// would restore a duplicate copy under .claude/ on the next sync.
	var helperExclude []string
	if promotedNested {
		helperExclude = append(helperExclude, claudeMainFile)
	}
	helpers, err := im.captureHelperFiles(root, "claude", helperExclude...)
	if err != nil {
		return err
	}
	if c.mcps, err = im.importClaudeMCPWithSettings(root, im.importSourcePath(root, src.MCPs), layout.dir); err != nil {
		return err
	}
	if c.commands, err = im.importClaudeCommands(root, im.importSourcePath(root, src.Commands), layout); err != nil {
		return err
	}
	settingsImport, err := im.importClaudeSettingsOverlay(root, im.importSourcePath(root, src.Settings))
	if err != nil {
		return err
	}
	environments, err := im.importClaudeLaunch(root, src, layout)
	if err != nil {
		return err
	}
	im.printImportSummary(importKindCounts{spec.KindRule: c.rules, spec.KindAgent: c.agents, spec.KindSkill: c.skills, spec.KindHook: c.hooks, spec.KindMCP: c.mcps, spec.KindCommand: c.commands, spec.KindEnvironment: environments}, "")
	switch mainResult {
	case mirrorUnchanged:
		verb := "says"
		if strings.Contains(mainSrc, " and ") {
			verb = "say"
		}
		im.output().Summaryf("  → %s unchanged (it already holds what %s %s)\n", agnosticMainFile, mainSrc, verb)
	}
	im.noteRepeatedClaudeModels(filepath.Join(root, layout.agents))
	if promotedNested {
		im.noteNestedClaudeEntryFile(root)
	}
	im.noteNestedClaudeMainFiles(root, nestedLeftBehind)
	if settingsImport.seeded {
		im.output().Summaryf("  → %s seeded from %s/settings.json (carries non-hook settings across re-syncs)\n",
			claudeOverlayRelPath(), claudeDir)
	}
	if settingsImport.effortMoved {
		im.output().Summaryf("  → %s seeded with effortLevel from %s/settings.json\n",
			filepath.Join(src.Settings, claudeSettingsSpec), claudeDir)
	}
	if settingsImport.permissionsMoved {
		im.output().Summaryf("  → %s seeded with permissions from %s/settings.json\n",
			filepath.Join(src.Settings, claudePermissionsSpec+".yaml"), claudeDir)
	}
	for _, h := range helpers {
		im.output().Summaryf("  → %s seeded from %s/%s\n",
			filepath.Join(config.AgnosticOverlayDir, "claude", h), claudeDir, h)
	}
	leftovers, err := im.claudeFilesNotImported(root, layout, mainSrc, environments > 0, im.files)
	if err != nil {
		return err
	}
	im.reportClaudeFilesNotImported(leftovers)
	if err := original.resolveClaudeNativeRefs(root, src, layout, im.sourceScope().claudeWrites, skillRefs); err != nil {
		return err
	}
	return nil
}

// nestedClaudeMainFile is the project-nested Claude Code instructions
// file. Per the Claude Code docs a project CLAUDE.md may live at either
// `./CLAUDE.md` or `./.claude/CLAUDE.md`; both are auto-loaded project
// memory. agnostic-ai treats the nested form as the project's main
// instructions when no root CLAUDE.md exists.
var nestedClaudeMainFile = filepath.Join(claudeDir, claudeMainFile)

// nestedClaudeAgentsMainFile is the nested half of the AGENTS.md
// fallback. code.claude.com/docs/en/memory: "At session start: every
// AGENTS.md and .claude/AGENTS.md in your working directory and the
// directories above it."
var nestedClaudeAgentsMainFile = filepath.Join(claudeDir, claudeAgentsMainFile)

// claudeMainFileRung is one step of the precedence chain
// mirrorClaudeMainFile walks.
type claudeMainFileRung struct {
	// name is the project-relative path of the candidate file.
	name string
	// nested marks the .claude/CLAUDE.md rung, whose promotion tells the
	// caller not to also capture the same file as a claude-private
	// helper overlay.
	nested bool
	// sharedEntryPoint marks a rung another importer owns outright (the
	// root AGENTS.md is codex's, amp's, and warp's own main file). The
	// rung is skipped when such an importer runs in the same invocation.
	sharedEntryPoint bool
}

// claudeMainFileChain is the order `import claude` looks for the
// project's Claude Code instructions, mirroring the vendor's own read
// order: a CLAUDE.md anywhere suppresses the AGENTS.md fallback
// entirely ("By default, Claude reads AGENTS.md only when you have no
// CLAUDE.md in your working directory or above it"), and the nested
// copy of each pair is the lower-ranked one here because the root file
// is the conventional home.
var claudeMainFileChain = []claudeMainFileRung{
	{name: claudeMainFile},
	{name: nestedClaudeMainFile, nested: true},
	{name: claudeAgentsMainFile, sharedEntryPoint: true},
	{name: nestedClaudeAgentsMainFile},
}

// agentsMainFileImporters names every import source whose own top-level
// instructions file is the root AGENTS.md. When one of them runs in the
// same invocation as claude it mirrors that file itself (and codex also
// shreds it into rule specs), so claude must not claim it too.
var agentsMainFileImporters = map[string]bool{
	"codex": true, "amp": true, "warp": true,
	"crush": true, "kiro": true, "opencode": true,
}

// mirrorClaudeMainFile mirrors the project's Claude main instructions to
// <root>/.agnostic-ai/AGNOSTIC_AI.md so `sync` distributes the body to
// every target's native entry-point (AGENTS.md, GEMINI.md, ...).
//
// Source precedence is claudeMainFileChain: CLAUDE.md, then
// .claude/CLAUDE.md, then AGENTS.md, then .claude/AGENTS.md. Promoting
// a lower rung is what lets a project that keeps its instructions
// somewhere other than the root CLAUDE.md (all three are documented
// Claude Code read paths) still feed codex, gemini, and the rest.
// Without it, those targets receive only the generic pointer template.
//
// The root AGENTS.md rung is skipped when codex, amp, warp, crush,
// kiro, or opencode imports in the same invocation: that file is their
// own main file, and reading one file from two importers would slice
// the same rules twice.
//
// Returns (result, srcName, promotedNested, err): result is mirrorAbsent
// on a project with no Claude instructions at all (callers suppress the
// summary line); srcName names the file the body came from; promotedNested
// is true when the nested .claude/CLAUDE.md was used, written or kept
// unchanged, signaling the caller to skip capturing it as a
// claude-private helper overlay.
func (im importer) mirrorClaudeMainFile(root string) (result mirrorResult, srcName string, promotedNested bool, err error) {
	if body, ok, err := im.claudeCompanionBody(root); err != nil || ok {
		if err != nil {
			return mirrorAbsent, claudeMainFile, false, err
		}
		pair := claudeAgentsMainFile + " and " + claudeMainFile
		changed, fenced := im.companionChanged(root)
		if fenced && len(changed) == 0 {
			return mirrorUnchanged, pair, false, nil
		}
		label := pair
		if fenced && len(changed) == 1 {
			label = changed[0]
		}
		result, err := im.mirrorBodyAs(root, claudeMainFile, label, body, claudeAgentsMainFile)
		if result == mirrorUnchanged {
			return result, pair, false, err
		}
		return result, label, false, err
	}
	claimed := im.rootAgentsMainFileClaimedByPeer()
	for _, rung := range claudeMainFileChain {
		if rung.sharedEntryPoint && claimed {
			continue
		}
		result, err = im.mirrorMainFile(root, rung.name)
		if err == nil && result == mirrorAbsent {
			continue
		}
		return result, rung.name, rung.nested && result != mirrorAbsent, err
	}
	return mirrorAbsent, claudeMainFile, false, nil
}

// rootAgentsMainFileClaimedByPeer reports whether another source in the
// current `import` run owns the root AGENTS.md.
func (im importer) rootAgentsMainFileClaimedByPeer() bool {
	for _, s := range im.sourceScope().sources {
		if agentsMainFileImporters[s] {
			return true
		}
	}
	return false
}

// mirrorResult is what mirrorMainFile did with the imported entry point.
type mirrorResult int

const (
	// mirrorAbsent: the source file does not exist; nothing to report.
	mirrorAbsent mirrorResult = iota
	// mirrorWritten: AGNOSTIC_AI.md was (re)seeded from the source.
	mirrorWritten
	// mirrorUnchanged: AGNOSTIC_AI.md already holds what the source says,
	// or the source is the view sync renders from a fenced AGNOSTIC_AI.md.
	mirrorUnchanged
	// mirrorMerged: the source's new sections were added to the
	// instructions AGNOSTIC_AI.md already held.
	mirrorMerged
	// mirrorKept: a fenced AGNOSTIC_AI.md was left as is although the
	// source differs from its view; the user merges the edit by hand.
	mirrorKept
)

// mirrorMainFile copies <root>/<srcName> to
// <root>/.agnostic-ai/AGNOSTIC_AI.md. Returns mirrorAbsent when the
// source is absent so the caller can skip its "seeded from <src>"
// summary line, and mirrorKept when a fenced source is kept. Each importer calls this with the target's own
// top-level instructions filename so the project keeps a CLI-agnostic
// copy under the managed directory. Instructions it already holds stay,
// and the source's new sections are added (see mirrorBody).
//
// The generated appendices (inlined rules + target-overview) are
// stripped before the write: they are per-entry-point derived output,
// not part of the canonical body, and carrying them back would
// duplicate them on the next sync (and leak target-specific rule copies
// into every other target's entry-point).
//
// The agnostic-ai provenance header is stripped too, exactly as it is
// for per-rule and per-skill specs. A synced entry-point (CLAUDE.md,
// AGENTS.md, ...) carries the header on line 1; carrying it back would
// reseed the source you are meant to edit with a "Do not edit" banner
// and break import->sync byte-stability (#429).
func (im importer) mirrorMainFile(root, srcName string) (mirrorResult, error) {
	src := filepath.Join(root, srcName)
	data, err := im.readEntryFile(root, src)
	if errors.Is(err, fs.ErrNotExist) {
		return mirrorAbsent, nil
	}
	if err != nil {
		return mirrorAbsent, fmt.Errorf("mirror %s: %w", srcName, err)
	}
	return im.mirrorBody(root, srcName, header.Strip(adapters.StripGeneratedAppendices(string(data))))
}

// claudeCompanionBody returns the shared body for a root CLAUDE.md that
// imports the AGENTS.md beside it: the AGENTS.md text, then what only
// CLAUDE.md says in a `::target claude` fence. ok is false when CLAUDE.md
// does not import AGENTS.md or either file is absent.
func (im importer) claudeCompanionBody(root string) (body string, ok bool, err error) {
	claude, err := im.readEntryFile(root, filepath.Join(root, claudeMainFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("mirror %s: %w", claudeMainFile, err)
	}
	rest, ok := adapters.SplitAgentsCompanion(header.Strip(adapters.StripGeneratedAppendices(string(claude))))
	if !ok {
		return "", false, nil
	}
	agents, err := im.readEntryFile(root, filepath.Join(root, claudeAgentsMainFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("mirror %s: %w", claudeAgentsMainFile, err)
	}
	body = strings.TrimRight(header.Strip(adapters.StripGeneratedAppendices(string(agents))), "\n") + "\n"
	if rest != "" {
		body += "\n::target claude\n" + rest + "\n::end\n"
	}
	return body, true, nil
}

// companionChanged lists, of AGENTS.md and CLAUDE.md in that order, the
// files that differ from what sync renders from a fenced AGNOSTIC_AI.md.
// The rebuilt companion body is never equal to either rendered file, so
// each file is compared with its own view. fenced is false when
// AGNOSTIC_AI.md is missing or has no ::target fence, and then changed is
// nil. A file that cannot be read counts as changed.
func (im importer) companionChanged(root string) (changed []string, fenced bool) {
	files := im.files
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.SetProjectFileAccess(files)
	raw, err := sess.ReadInstructionsFile(root, agnosticMainFile)
	if err != nil {
		return nil, false
	}
	source := header.Strip(string(raw))
	if !hasTargetFences(source) {
		return nil, false
	}
	for _, name := range []string{claudeAgentsMainFile, claudeMainFile} {
		data, err := im.readEntryFile(root, filepath.Join(root, name))
		if err != nil {
			changed = append(changed, name)
			continue
		}
		body := header.Strip(adapters.StripGeneratedAppendices(string(data)))
		if !im.matchesRenderedView(root, name, source, body) {
			changed = append(changed, name)
		}
	}
	return changed, true
}

// mirrorBody writes body, captured from srcName, to AGNOSTIC_AI.md.
// alsoCaptured names other entry points whose text body holds, so the
// uncaptured-content warning skips them.
func (im importer) mirrorBody(root, srcName, body string, alsoCaptured ...string) (mirrorResult, error) {
	return im.mirrorBodyAs(root, srcName, srcName, body, alsoCaptured...)
}

// mirrorBodyAs is mirrorBody with label naming the source in the summary
// lines, while srcName stays the path that is read and compared.
func (im importer) mirrorBodyAs(root, srcName, label, body string, alsoCaptured ...string) (mirrorResult, error) {
	files := im.files
	dst := filepath.Join(root, agnosticMainFile)
	current := ""
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.SetProjectFileAccess(files)
	existing, readErr := sess.ReadInstructionsFile(root, agnosticMainFile)
	if _, refused := errors.AsType[*projectfs.LinkRefusal](readErr); refused {
		return mirrorAbsent, readErr
	}
	if readErr == nil {
		current = header.Strip(string(existing))
		// A fenced source renders a per-file view; when the imported entry
		// point is exactly that view there is nothing new to capture.
		if hasTargetFences(current) &&
			(strings.TrimSpace(current) == strings.TrimSpace(body) || im.matchesRenderedView(root, srcName, current, body)) {
			return mirrorUnchanged, nil
		}
	}
	// Instructions already captured, before this run or by an earlier
	// source in it, are the user's: add what is new instead of replacing
	// them (#1595).
	if !isEntryPointSeed(current) {
		// A fenced source renders a view per tool, so an edit to one view
		// cannot be placed without knowing which block it belongs to.
		if hasTargetFences(current) {
			im.output().Summaryf("  ! %s differs from what sync renders from the fenced %s; %s is unchanged, so merge the edit into it by hand\n", label, agnosticMainFile, agnosticMainFile)
			return mirrorKept, nil
		}
		merged, titles, twice := markdown.FoldText(current, current, body)
		// A multi-source run still writes, so the preview sees each
		// source's proposal.
		if merged == current && len(im.sourceScope().sources) == 0 {
			return mirrorUnchanged, nil
		}
		if err := im.importWriteFile(dst, []byte(merged), 0o644); err != nil {
			return mirrorAbsent, fmt.Errorf("write %s: %w", dst, err)
		}
		im.reportMerged(titles, twice, label)
		return mirrorMerged, nil
	}

	if err := im.importMkdirAll(filepath.Dir(dst)); err != nil {
		return mirrorAbsent, fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if err := im.importWriteFile(dst, []byte(body), 0o644); err != nil {
		return mirrorAbsent, fmt.Errorf("write %s: %w", dst, err)
	}
	im.output().Summaryf("  → %s seeded from %s\n", agnosticMainFile, label)
	im.warnUncapturedEntryPoints(root, body, append([]string{srcName}, alsoCaptured...)...)
	return mirrorWritten, nil
}

// hasTargetFences reports whether body holds a ::target fence the spec
// parser reads, not just the words in prose.
func hasTargetFences(body string) bool {
	return spec.FilterFences(body, []string{"\x00"}) != body
}

// matchesRenderedView reports whether body is the view sync renders for
// srcName from the fenced source. It renders with the project's config,
// so the readers are the enabled targets with their outputs.<t>.file
// overrides, exactly as sync computes them. Without a loadable config
// there is no view to trust, so it reports false.
func (im importer) matchesRenderedView(root, srcName, source, body string) bool {
	files := im.files
	cfg, _, err := config.LoadWithAccess(root, files)
	if err != nil {
		return false
	}
	host := im.hostForImport()
	if renderedViewIsWithAccess(host, cfg, spec.Bundle{}, srcName, source, body, files) {
		return true
	}
	if !hasTargetFences(source) {
		return false
	}
	// Inlined rules and code review sections decide whether CLAUDE.md
	// imports AGENTS.md or repeats its text, so retry with the specs.
	_, bundle, err := im.loadProjectForComparison(root)
	if err != nil {
		return false
	}
	return renderedViewIsWithAccess(host, cfg, bundle, srcName, source, body, files)
}

func (im importer) loadProjectForComparison(root string) (*config.Config, spec.Bundle, error) {
	out := im.output()
	var load func([]spec.Layer) (spec.Bundle, error)
	if im.files.Git != nil {
		load = func(layers []spec.Layer) (spec.Bundle, error) {
			return spec.LoadLayeredWithAccess(layers, im.files)
		}
	}
	_, stderr := im.streams()
	return im.hostForImport().LoadProject(root, importProjectLoad{files: im.files, load: load, out: out, warnings: stderr})
}

func renderedViewIsWithAccess(host importHost, cfg *config.Config, bundle spec.Bundle, srcName, source, body string, access projectfs.Access) bool {
	files, err := host.EntryPoints(access, cfg, bundle, cfg.Targets, source)
	if err != nil {
		return false
	}
	want := filepath.ToSlash(srcName)
	for _, f := range files {
		if filepath.ToSlash(f.Path) != want {
			continue
		}
		view := header.Strip(adapters.StripGeneratedAppendices(f.Content))
		return strings.TrimRight(view, "\n") == strings.TrimRight(body, "\n")
	}
	return false
}

// copyMarkdownDir copies every top-level *.md file from srcDir into
// dstDir. Subdirectories and non-.md entries are skipped. The
// agnostic-ai provenance header (when present) is stripped so a
// roundtrip does not carry it back into source specs. A missing srcDir
// copies nothing.
func (im importer) copyMarkdownDir(srcDir, dstDir string) (int, error) {
	written, err := im.copyMarkdownDirTo(srcDir, dstDir)
	return len(written), err
}

// copyMarkdownDirTo is copyMarkdownDir that returns each destination it
// wrote. A native file with the flat name of a namespaced command spec
// goes to that spec.
func (im importer) copyMarkdownDirTo(srcDir, dstDir string) ([]string, error) {
	return im.copyMarkdownDirSkipping(srcDir, dstDir, nil)
}

// copyMarkdownDirSkipping is copyMarkdownDirTo that leaves out each source
// path in skip.
func (im importer) copyMarkdownDirSkipping(srcDir, dstDir string, skip map[string]bool) ([]string, error) {
	if !im.dirExists(srcDir) || im.skippedByImportAll(im.importAllRoot(), srcDir, true) {
		return nil, nil
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", srcDir, err)
	}
	flat := im.flatCommandSpecs(dstDir)
	var written []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		if skip[src] || im.skippedByImportAll(im.importAllRoot(), src, false) {
			continue
		}
		dst := filepath.Join(dstDir, e.Name())
		keepName := ""
		stem := strings.TrimSuffix(e.Name(), ".md")
		if s, ok := flat[stem]; ok {
			dst = s.path
			if s.name != stem {
				keepName = s.name
			}
		}
		if err := im.copyMarkdownFileNamed(src, dst, keepName); err != nil {
			return written, err
		}
		written = append(written, dst)
	}
	return written, nil
}

// flatCommandSpec is a command spec whose `group:name` the importing tool
// writes under another file name.
type flatCommandSpec struct{ path, name string }

// flatCommandSpecs maps each flat name the importing tool writes a
// command spec in dir under, such as `git-commit` for `git:commit`, to
// that spec, so an edit to the native file reaches it and keeps its name.
func (im importer) flatCommandSpecs(dir string) map[string]flatCommandSpec {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var commands []spec.Entry
	var paths []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := im.readRegular(path)
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".md")
		meta, _, _ := markdownSpecFrontmatter(data)
		if n, _ := meta["name"].(string); n != "" {
			name = n
		}
		commands = append(commands, spec.Entry{Kind: spec.KindCommand, Name: name})
		paths = append(paths, path)
	}
	out := map[string]flatCommandSpec{}
	for i, c := range adapters.FlatCommandNames(spec.Bundle{Commands: commands}, im.sourceScope().target).Commands {
		if c.Name != commands[i].Name || c.Name+".md" != filepath.Base(paths[i]) {
			out[c.Name] = flatCommandSpec{path: paths[i], name: commands[i].Name}
		}
	}
	return out
}

// copyMarkdownTree copies every *.md file under srcDir into dstDir,
// preserving the relative subdirectory path. Scoped rules now emit under
// .claude/rules/<scope>/<name>.md, so a flat top-level copy would drop the
// nested files; walking the tree round-trips them back into
// <dstDir>/<scope>/<name>.md (#411, claude target). The agnostic-ai
// provenance header is stripped per file. Caller ensures srcDir exists.
func (im importer) copyMarkdownTree(srcDir, dstDir string) (int, error) {
	count := 0
	if im.skippedByImportAll(im.importAllRoot(), srcDir, true) {
		return 0, nil
	}
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("%s: %w", path, walkErr)
		}
		if path != srcDir && leftOutOfImport(d.Name(), d.IsDir()) {
			return skipLeftOut(d.IsDir())
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if im.syncedRuleHasSource(path, rel, dstDir) || im.skippedByImportAll(im.importAllRoot(), path, false) {
			return nil
		}
		if err := im.copyMarkdownFile(path, filepath.Join(dstDir, rel)); err != nil {
			return err
		}
		count++
		return nil
	})
	if err != nil {
		return count, err
	}
	return count, nil
}

// copyMarkdownFile reads src, strips the agnostic-ai provenance header
// when present, and writes the result to dst. Missing src is a no-op
// so callers can probe optional paths without pre-checking existence.
func (im importer) copyMarkdownFile(src, dst string) error {
	return im.copyMarkdownFileNamed(src, dst, "")
}

// copyMarkdownFileNamed is copyMarkdownFile that sets the spec's `name`
// to name when it is not empty.
func (im importer) copyMarkdownFileNamed(src, dst, name string) error {
	data, err := im.readRegular(src)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read %s: %w", src, err)
	}
	importReadingNative(src)
	out := repairLooseFrontmatter([]byte(header.Strip(string(data))))
	if name != "" {
		out = withSpecName(out, name)
	}
	existing, err := im.readRegular(dst)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", dst, err)
	}
	target := im.sourceScope().target
	if out, err = im.reconcileImportedModel(existing, out, dst, importedHasKey(out, "model") || commandFormatsWithModel[target]); err != nil {
		return fmt.Errorf("scope model in %s: %w", dst, err)
	}
	if err := im.importMkdirAll(filepath.Dir(dst)); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if existing != nil && addsOnlyOwnModelEntries(existing, out, importModelTargets(target)) {
		im = im.merging()
	}
	if err := im.importWriteMarkdown(dst, out, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

// mkdirAllSources creates each non-empty source directory under root.
func (im importer) mkdirAllSources(root string, dirs ...string) error {
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if err := im.importMkdirAll(im.importSourcePath(root, d)); err != nil {
			return fmt.Errorf("mkdir %s: %w", d, err)
		}
	}
	return nil
}

// withSpecName sets the frontmatter `name` of a markdown spec, adding
// frontmatter when it has none.
func withSpecName(data []byte, name string) []byte {
	mapping, rest, ok := textedit.FrontmatterNode(data)
	if !ok {
		return []byte("---\n" + textedit.YAMLFrontmatterLine("name", name) + "---\n\n" + string(data))
	}
	value := &yaml.Node{Kind: yaml.ScalarNode, Value: name}
	set := false
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "name" {
			mapping.Content[i+1], set = value, true
		}
	}
	if !set {
		mapping.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Value: "name"}, value}, mapping.Content...)
	}
	out, err := encodeFrontmatter(mapping, rest, "command")
	if err != nil {
		return data
	}
	return out
}
