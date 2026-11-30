package cli

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Summary kinds for what an import writes besides specs.
const (
	importKindInstructions spec.Kind = "instructions"
	importKindOverlay      spec.Kind = "overlay"
	importKindOther        spec.Kind = "other"
)

// importSummaryKinds is the order every import summary lists kinds in,
// with the noun each count takes.
var importSummaryKinds = []struct {
	kind spec.Kind
	noun string
}{
	{spec.KindRule, "rule"},
	{spec.KindAgent, "agent"},
	{spec.KindSkill, "skill"},
	{spec.KindCommand, "command"},
	{spec.KindHook, "hook"},
	{spec.KindMCP, "MCP server"},
	{spec.KindSettings, "settings spec"},
	{spec.KindReview, "review"},
	{spec.KindEnvironment, "environment"},
	{spec.KindIgnore, "ignore file"},
	{importKindInstructions, "instructions file"},
	{importKindOverlay, "overlay"},
	{importKindOther, "other file"},
}

// importKindCounts is what one importer read, per kind.
type importKindCounts = map[spec.Kind]int

// importSummaryLine is the one line an importer ends with: the kinds it
// read something of, in a fixed order, or that source held nothing. The
// counts are what the importer read, so a re-import counts specs it
// leaves unchanged too. note, when set, follows in brackets.
func importSummaryLine(counts importKindCounts, source, note string) string {
	var parts []string
	for _, k := range importSummaryKinds {
		if n := counts[k.kind]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s%s", n, k.noun, plural(n)))
		}
	}
	line := "imported " + strings.Join(parts, ", ")
	if len(parts) == 0 {
		line = "nothing to import"
		if source != "" {
			line += " from " + source
		}
	}
	if note != "" {
		line += " (" + note + ")"
	}
	return line + "\n"
}

// printImportSummary prints the summary line of the source now
// importing. A preview imported nothing, so it prints no such line. In a
// guarded run the line counts what the run leaves on disk for the
// source, specs, settings and the shared instructions file alike, so it
// waits for the run to finish (see importSummaries); counts, what the
// importer read, only stand in when the output cannot wait.
func printImportSummary(counts importKindCounts, note string) {
	if importSandbox != "" {
		return
	}
	line := importSummaryLine(counts, importScopeTarget, note)
	if importSummaries == nil || importRecording == nil || importTxn == nil {
		summaryf("%s", line)
		return
	}
	// The first line of a source covers all it writes, so an importer
	// that reports twice gets one line.
	if slices.ContainsFunc(importSummaries.slots, func(s *importSummarySlot) bool { return s.source == importScopeTarget }) {
		return
	}
	slot := &importSummarySlot{source: importScopeTarget, note: note, line: line}
	if importHookConfig != nil {
		slot.dirs = sourceDirsByKind(importHookConfig.Sources)
	}
	importSummaries.slots = append(importSummaries.slots, slot)
	summaryf(importSummaryMark, len(importSummaries.slots)-1)
}

// importSummaryMark stands in the held output for a summary line until
// the run knows what it left on disk.
const importSummaryMark = "\x00import-summary %d\x00\n"

type importSummarySlot struct {
	source string
	note   string
	dirs   map[spec.Kind]string
	line   string
}

// importSummaryHold holds the summary lines of a run whose output
// withHeldOutput holds back.
type importSummaryHold struct {
	slots []*importSummarySlot
}

// importSummaries is the active hold, or nil when output prints as it
// comes. Sequential use only, like importSandbox.
var importSummaries *importSummaryHold

// settle sets each held line from the entries the run leaves.
func (h *importSummaryHold) settle(entries []importPreviewEntry) {
	if h == nil {
		return
	}
	for _, slot := range h.slots {
		slot.line = importSummaryLine(importWrittenCounts(entries, slot.source, slot.dirs), slot.source, slot.note)
	}
}

// fill puts each held line in place of its mark in out.
func (h *importSummaryHold) fill(out []byte) []byte {
	if h == nil {
		return out
	}
	for i, slot := range h.slots {
		out = bytes.Replace(out, fmt.Appendf(nil, importSummaryMark, i), []byte(slot.line), 1)
	}
	return out
}

// importWrittenCounts counts, per kind, what the run left on disk from
// source: a skill counts once however many of its files were written,
// and a file created and then removed again does not count.
func importWrittenCounts(entries []importPreviewEntry, source string, dirs map[spec.Kind]string) importKindCounts {
	units := map[string]spec.Kind{}
	for _, e := range entries {
		if !slices.Contains(e.sources, source) || !e.existed && e.after == nil {
			continue
		}
		kind, unit := importSummaryUnit(e.path, dirs)
		units[unit] = kind
	}
	counts := importKindCounts{}
	for _, kind := range units {
		counts[kind]++
	}
	return counts
}

// importSummaryUnit names the kind of the written file path and the unit
// it belongs to: the skill folder for a skill file, the file otherwise.
func importSummaryUnit(path string, dirs map[spec.Kind]string) (spec.Kind, string) {
	path = filepath.ToSlash(filepath.Clean(path))
	if path == agnosticMainFile {
		return importKindInstructions, path
	}
	for kind, dir := range dirs {
		if dir == "" {
			continue
		}
		dir = filepath.ToSlash(filepath.Clean(dir))
		rest, ok := strings.CutPrefix(path, dir+"/")
		if !ok {
			continue
		}
		if kind == spec.KindSkill {
			name, _, _ := strings.Cut(rest, "/")
			return kind, dir + "/" + name
		}
		return kind, path
	}
	if strings.HasPrefix(path, agnosticOverlayDir+"/") {
		return importKindOverlay, path
	}
	return importKindOther, path
}
