package importer

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/markdown"
)

// warnUncapturedEntryPoints prints a warning for every target root
// entry-point file that exists in the project, is hand-authored (no
// agnostic-ai header), and holds content different from the body just
// captured into AGNOSTIC_AI.md from mirroredSrc.
//
// import mirrors a single source entry-point into the shared body. A
// sibling entry-point with unique content (e.g. a project keeping both a
// rich CLAUDE.md and a distinct AGENTS.md) would otherwise be overwritten
// by the next sync with no notice, silently discarding real instructions
// (#415). Surfacing it lets the user merge that content into
// AGNOSTIC_AI.md before syncing.
//
// Generated siblings (carrying the agnostic-ai header) are skipped: sync
// rewrites them with the same body, so nothing is lost. Under `import
// all` the root AGENTS.md is skipped too: foldRootAgentsMainFile merges
// it once every importer has run. A run of several sources holds the
// warning until all of them finish.
func (im Importer) warnUncapturedEntryPoints(root, capturedBody string, mirroredSrcs ...string) {
	scope := im.SourceScope()
	for _, rel := range adapters.ConventionalEntryPointPaths() {
		if slices.Contains(mirroredSrcs, rel) || rel == ClaudeAgentsMainFile && scope.all != nil {
			continue
		}
		data, err := im.readRegular(filepath.Join(root, rel))
		if err != nil {
			continue
		}
		if im.uncapturedEntryBody(root, rel, capturedBody, string(data)) == "" {
			continue
		}
		if held := scope.heldEntryPoints; held != nil {
			if !slices.Contains(*held, rel) {
				*held = append(*held, rel)
			}
			continue
		}
		im.printUncapturedEntryPoint(rel)
	}
}

func (im Importer) printUncapturedEntryPoint(rel string) {
	im.output().Summaryf("  ! %s has unique content not captured by this import — sync will overwrite it with the shared body. Merge it into %s first to keep it.\n",
		rel, AgnosticMainFile)
}

// HoldEntryPointWarnings returns an importer that queues warnings and a
// function that prints the ones still true after every source has run.
func (im Importer) HoldEntryPointWarnings(root string) (Importer, func()) {
	var held []string
	scope := im.SourceScope()
	scope.heldEntryPoints = &held
	return im.WithSourceScope(scope), func() {
		for _, rel := range held {
			if !im.entryPointCaptured(root, rel) {
				im.printUncapturedEntryPoint(rel)
			}
		}
	}
}

// entryPointCaptured reports whether AGNOSTIC_AI.md, as the run left it,
// holds every section of the entry point rel. It goes by the text on
// disk, not by which source was meant to read rel, so a source that
// failed before it merged the file does not silence the warning.
func (im Importer) entryPointCaptured(root, rel string) bool {
	files := im.Files
	data, err := im.readRegular(filepath.Join(root, rel))
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.SetProjectFileAccess(files)
	main, err := sess.ReadInstructionsFile(root, AgnosticMainFile)
	if err != nil {
		return false
	}
	captured := header.Strip(string(main))
	body := im.uncapturedEntryBody(root, rel, captured, string(data))
	if body == "" {
		return true
	}
	if hasTargetFences(captured) {
		return false
	}
	_, titles, twice := markdown.FoldText(captured, captured, body)
	return len(titles) == 0 && len(twice) == 0
}

func (im Importer) uncapturedEntryBody(root, rel, capturedBody, raw string) string {
	if header.Has(raw) {
		return ""
	}
	want := strings.TrimSpace(capturedBody)
	body := strings.TrimSpace(adapters.StripGeneratedAppendices(raw))
	if body == "" || body == want || rel == ClaudeMainFile && adapters.IsAgentsCompanion(body) {
		return ""
	}
	if strings.Contains(want, "::target") && im.matchesRenderedView(root, rel, capturedBody, body) {
		return ""
	}
	return body
}

// FoldRootAgentsMainFile appends to AGNOSTIC_AI.md the sections of a
// hand-written root AGENTS.md that it does not hold yet, seeding it when
// absent or still the placeholder, and reports whether it wrote. `import
// all` never detects codex from AGENTS.md alone, since many tools read
// that file, so without this its text would be left for sync to
// overwrite.
func (im Importer) FoldRootAgentsMainFile(root string) (bool, error) {
	files := im.Files
	data, err := im.readEntryFile(root, filepath.Join(root, ClaudeAgentsMainFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", ClaudeAgentsMainFile, err)
	}
	if header.Has(string(data)) {
		return false, nil
	}
	dst := filepath.Join(root, AgnosticMainFile)
	sess := adapters.NewSession(adapters.DiscardNotes)
	sess.SetProjectFileAccess(files)
	existing, err := sess.ReadInstructionsFile(root, AgnosticMainFile)
	if errors.Is(err, fs.ErrNotExist) || err == nil && IsEntryPointSeed(header.Strip(string(existing))) {
		result, err := im.MirrorMainFile(root, ClaudeAgentsMainFile)
		return result == mirrorWritten, err
	}
	if err != nil {
		return false, err
	}
	captured := string(existing)
	body := im.uncapturedEntryBody(root, ClaudeAgentsMainFile, captured, string(data))
	if body == "" {
		return false, nil
	}
	if hasTargetFences(captured) {
		im.output().Summaryf("  ! %s differs from what sync renders from the fenced %s; %s is unchanged, so merge the edit into it by hand\n", ClaudeAgentsMainFile, AgnosticMainFile, AgnosticMainFile)
		return false, nil
	}
	result, err := im.foldSections(dst, captured, body, ClaudeAgentsMainFile)
	return result == mirrorMerged, err
}

// foldSections appends to dst, which holds captured, each section of body
// it does not hold yet, and names them.
func (im Importer) foldSections(dst, captured, body, srcName string) (mirrorResult, error) {
	merged, titles, twice := markdown.FoldText(captured, captured, body)
	if len(titles) == 0 {
		return MirrorUnchanged, nil
	}
	if err := im.ImportWriteFile(dst, []byte(merged), 0o644); err != nil {
		return mirrorAbsent, fmt.Errorf("write %s: %w", dst, err)
	}
	im.reportMerged(titles, twice, srcName)
	return mirrorMerged, nil
}

func (im Importer) reportMerged(titles, twice []string, srcName string) {
	if len(twice) > 0 {
		im.output().Summaryf("  ! %s now holds two versions of %s; keep the one you want\n", AgnosticMainFile, strings.Join(twice, ", "))
	}
	if len(titles) == 0 {
		return
	}
	noun := "sections"
	if len(titles) == 1 {
		noun = "section"
	}
	im.output().Summaryf("  → merged %d %s from %s into %s: %s\n",
		len(titles), noun, srcName, AgnosticMainFile, strings.Join(titles, ", "))
}

// IsEntryPointSeed reports whether body is exactly the placeholder text
// sync seeds into AGNOSTIC_AI.md, which an import replaces. The older
// long template is only known by its lead, and the user may have written
// below it, so a file that opens with it is merged into instead.
func IsEntryPointSeed(body string) bool {
	b := strings.TrimSpace(body)
	return b == "" || b == strings.TrimSpace(adapters.EntryPointBody())
}
