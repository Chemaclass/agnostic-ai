package cli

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
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// warnUncapturedEntryPointsWithAccess prints a warning for every target root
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
// warning until all of them finished (see flushEntryPointWarnings).
func warnUncapturedEntryPointsWithAccess(root, capturedBody string, files projectfs.Access, mirroredSrcs ...string) {
	im := importer{files: files}
	for _, rel := range adapters.ConventionalEntryPointPaths() {
		if slices.Contains(mirroredSrcs, rel) || rel == claudeAgentsMainFile && importingAll() {
			continue
		}
		data, err := im.readRegular(filepath.Join(root, rel))
		if err != nil {
			continue
		}
		if uncapturedEntryBodyWithAccess(root, rel, capturedBody, string(data), files) == "" {
			continue
		}
		if heldEntryPointWarnings != nil {
			if !slices.Contains(*heldEntryPointWarnings, rel) {
				*heldEntryPointWarnings = append(*heldEntryPointWarnings, rel)
			}
			continue
		}
		printUncapturedEntryPoint(rel)
	}
}

func printUncapturedEntryPoint(rel string) {
	importRunOutput().Summaryf("  ! %s has unique content not captured by this import — sync will overwrite it with the shared body. Merge it into %s first to keep it.\n",
		rel, agnosticMainFile)
}

// heldEntryPointWarnings collects, while a run of several sources is in
// progress, the entry points the source that seeded AGNOSTIC_AI.md did
// not capture. A later source may still merge one. Sequential use only,
// like importRunSources.
var heldEntryPointWarnings *[]string

// holdEntryPointWarnings starts collecting the warnings of a run of
// several sources and returns the function that prints the ones still
// true once every source has run.
func holdEntryPointWarnings(root string, files projectfs.Access) (flush func()) {
	held := []string{}
	heldEntryPointWarnings = &held
	return func() {
		heldEntryPointWarnings = nil
		for _, rel := range held {
			if !entryPointCaptured(root, rel, files) {
				printUncapturedEntryPoint(rel)
			}
		}
	}
}

// entryPointCaptured reports whether AGNOSTIC_AI.md, as the run left it,
// holds every section of the entry point rel. It goes by the text on
// disk, not by which source was meant to read rel, so a source that
// failed before it merged the file does not silence the warning.
func entryPointCaptured(root, rel string, files projectfs.Access) bool {
	im := importer{files: files}
	data, err := im.readRegular(filepath.Join(root, rel))
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	sess := newProjectSessionWithAccess(files, adapters.DiscardNotes)
	main, err := sess.ReadInstructionsFile(root, agnosticMainFile)
	if err != nil {
		return false
	}
	captured := header.Strip(string(main))
	body := uncapturedEntryBodyWithAccess(root, rel, captured, string(data), files)
	if body == "" {
		return true
	}
	if hasTargetFences(captured) {
		return false
	}
	_, titles, twice := foldText(captured, captured, body)
	return len(titles) == 0 && len(twice) == 0
}

func uncapturedEntryBodyWithAccess(root, rel, capturedBody, raw string, files projectfs.Access) string {
	if header.Has(raw) {
		return ""
	}
	want := strings.TrimSpace(capturedBody)
	body := strings.TrimSpace(adapters.StripGeneratedAppendices(raw))
	if body == "" || body == want || rel == claudeMainFile && adapters.IsAgentsCompanion(body) {
		return ""
	}
	if strings.Contains(want, "::target") && matchesRenderedViewWithAccess(root, rel, capturedBody, body, files) {
		return ""
	}
	return body
}

func importingAll() bool {
	return importAllSkippedEntryFiles != nil
}

// foldRootAgentsMainFile appends to AGNOSTIC_AI.md the sections of a
// hand-written root AGENTS.md that it does not hold yet, seeding it when
// absent or still the placeholder, and reports whether it wrote. `import
// all` never detects codex from AGENTS.md alone, since many tools read
// that file, so without this its text would be left for sync to
// overwrite.
func foldRootAgentsMainFile(root string, files projectfs.Access) (bool, error) {
	im := importer{files: files}
	data, err := readEntryFileWithAccess(root, filepath.Join(root, claudeAgentsMainFile), files)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", claudeAgentsMainFile, err)
	}
	if header.Has(string(data)) {
		return false, nil
	}
	dst := filepath.Join(root, agnosticMainFile)
	sess := newProjectSessionWithAccess(files, adapters.DiscardNotes)
	existing, err := sess.ReadInstructionsFile(root, agnosticMainFile)
	if errors.Is(err, fs.ErrNotExist) || err == nil && isEntryPointSeed(header.Strip(string(existing))) {
		result, err := mirrorMainFileWithAccess(root, claudeAgentsMainFile, files)
		return result == mirrorWritten, err
	}
	if err != nil {
		return false, err
	}
	captured := string(existing)
	body := uncapturedEntryBodyWithAccess(root, claudeAgentsMainFile, captured, string(data), files)
	if body == "" {
		return false, nil
	}
	if hasTargetFences(captured) {
		importRunOutput().Summaryf("  ! %s differs from what sync renders from the fenced %s; %s is unchanged, so merge the edit into it by hand\n", claudeAgentsMainFile, agnosticMainFile, agnosticMainFile)
		return false, nil
	}
	result, err := im.foldSections(dst, captured, body, claudeAgentsMainFile)
	return result == mirrorMerged, err
}

// foldSections appends to dst, which holds captured, each section of body
// it does not hold yet, and names them.
func (im importer) foldSections(dst, captured, body, srcName string) (mirrorResult, error) {
	merged, titles, twice := foldText(captured, captured, body)
	if len(titles) == 0 {
		return mirrorUnchanged, nil
	}
	if err := im.importWriteFile(dst, []byte(merged), 0o644); err != nil {
		return mirrorAbsent, fmt.Errorf("write %s: %w", dst, err)
	}
	reportMerged(titles, twice, srcName)
	return mirrorMerged, nil
}

// foldText returns captured with each section of body that held lacks
// appended, the titles of those sections, and the titles held already
// has: an edited section comes back as a second copy. held is captured,
// plus any view rendered from it.
func foldText(captured, heldText, body string) (string, []string, []string) {
	var added, titles, twice []string
	// A code example that quotes a section does not capture it, so a
	// section without a fence is looked for outside code examples.
	have := collapseSpace(heldText)
	prose := collapseSpace(withoutCodeFences(heldText))
	held := map[string]bool{}
	for _, section := range markdownH2Sections(heldText) {
		held[sectionTitle(section)] = true
	}
	for _, section := range markdownH2Sections(body) {
		in := prose
		if withoutCodeFences(section) != section {
			in = have
		}
		if strings.Contains(in, collapseSpace(section)) {
			continue
		}
		added = append(added, section)
		titles = append(titles, fmt.Sprintf("%q", sectionTitle(section)))
		if held[sectionTitle(section)] {
			twice = append(twice, fmt.Sprintf("%q", sectionTitle(section)))
		}
	}
	if len(added) == 0 {
		return captured, nil, nil
	}
	return strings.TrimRight(captured, "\n") + "\n\n" + strings.Join(added, "\n\n") + "\n", titles, twice
}

// withoutCodeFences returns text with every fenced code block removed.
func withoutCodeFences(text string) string {
	lines := strings.Split(text, "\n")
	fenced := markdown.FencedLines(lines)
	var kept []string
	for i, line := range lines {
		if !fenced[i] {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func reportMerged(titles, twice []string, srcName string) {
	if len(twice) > 0 {
		importRunOutput().Summaryf("  ! %s now holds two versions of %s; keep the one you want\n", agnosticMainFile, strings.Join(twice, ", "))
	}
	if len(titles) == 0 {
		return
	}
	noun := "sections"
	if len(titles) == 1 {
		noun = "section"
	}
	importRunOutput().Summaryf("  → merged %d %s from %s into %s: %s\n",
		len(titles), noun, srcName, agnosticMainFile, strings.Join(titles, ", "))
}

// isEntryPointSeed reports whether body is exactly the placeholder text
// sync seeds into AGNOSTIC_AI.md, which an import replaces. The older
// long template is only known by its lead, and the user may have written
// below it, so a file that opens with it is merged into instead.
func isEntryPointSeed(body string) bool {
	b := strings.TrimSpace(body)
	return b == "" || b == strings.TrimSpace(adapters.EntryPointBody())
}

func markdownH2Sections(body string) []string {
	var sections []string
	var current []string
	flush := func() {
		if s := strings.TrimSpace(strings.Join(current, "\n")); s != "" {
			sections = append(sections, s)
		}
		current = nil
	}
	lines := strings.Split(body, "\n")
	fenced := markdown.FencedLines(lines)
	for i, line := range lines {
		if !fenced[i] && h2HeadingRE.MatchString(line) {
			flush()
		}
		current = append(current, line)
	}
	flush()
	return sections
}

func sectionTitle(section string) string {
	first, _, _ := strings.Cut(section, "\n")
	return strings.TrimSpace(strings.TrimLeft(first, "#"))
}

// collapseSpace reduces every run of whitespace to one space, so a section
// that differs from the body only in line wrapping still counts as held.
func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
