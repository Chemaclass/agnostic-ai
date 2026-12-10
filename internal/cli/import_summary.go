package cli

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/config"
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
// wrote something of, in a fixed order, then how many more it left as
// they were, or that source held nothing. note, when set, follows in
// brackets.
func importSummaryLine(counts importKindCounts, unchanged int, source, note string) string {
	var parts []string
	for _, k := range importSummaryKinds {
		if n := counts[k.kind]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s%s", n, k.noun, plural(n)))
		}
	}
	from := ""
	if source != "" {
		from = " from " + source
	}
	var line string
	switch {
	case len(parts) > 0:
		line = "imported " + strings.Join(parts, ", ")
	case unchanged > 0:
		line = "nothing new to import" + from
	default:
		line = "nothing to import" + from
	}
	var notes []string
	if unchanged > 0 {
		notes = append(notes, fmt.Sprintf("%d unchanged", unchanged))
	}
	if note != "" {
		notes = append(notes, note)
	}
	if len(notes) > 0 {
		line += " (" + strings.Join(notes, "; ") + ")"
	}
	return line + "\n"
}

// printImportSummary prints the summary line of the source now
// importing. A preview imported nothing, so it prints no such line. In a
// guarded run the line counts what the run leaves on disk for the
// source, specs, settings and the shared instructions file alike, so it
// waits for the run to finish (see importSummaries); counts, what the
// importer read, only stand in when the output cannot wait.
func (im importer) printImportSummary(counts importKindCounts, note string) {
	if im.files.IsPreview() {
		return
	}
	// The importer's tally cannot tell new from unchanged, so this line
	// counts everything it read.
	line := importSummaryLine(counts, 0, importScopeTarget, note)
	if importSummaries == nil || importRecording == nil || importTxn == nil {
		importRunOutput().Summaryf("%s", line)
		return
	}
	holdImportSummary(importScopeTarget, note, line, importHookConfig)
}

// holdImportSummary keeps a line for source in the held output, to be
// set from what the run leaves (see importSummaryHold.settle). The first
// line of a source covers all it writes, so an importer that reports
// twice gets one line.
func holdImportSummary(source, note, line string, cfg *config.Config) {
	if slices.ContainsFunc(importSummaries.slots, func(s *importSummarySlot) bool { return s.source == source }) {
		return
	}
	slot := &importSummarySlot{source: source, note: note, line: line}
	if cfg != nil {
		slot.dirs = sourceDirsByKind(cfg.Sources)
	}
	importSummaries.slots = append(importSummaries.slots, slot)
	importRunOutput().Summaryf(importSummaryMark, len(importSummaries.slots)-1)
}

// endImportSummary gives source, which finished, its summary line when
// its importer printed none, so every source of a run reports. Only a
// held run can tell what the source wrote, so an unheld one prints no
// such line.
func (im importer) endImportSummary(source string, cfg *config.Config) {
	if im.files.IsPreview() || importSummaries == nil || importRecording == nil || importTxn == nil {
		return
	}
	holdImportSummary(source, "", "", cfg)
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
// comes. Sequential use only.
var importSummaries *importSummaryHold

// settle sets each held line from the entries the run leaves.
func (h *importSummaryHold) settle(entries []importPreviewEntry) {
	if h == nil {
		return
	}
	for _, slot := range h.slots {
		written, unchanged := importWrittenCounts(entries, slot.source, slot.dirs)
		slot.line = importSummaryLine(written, unchanged, slot.source, slot.note)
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

// importWrittenCounts counts, per kind, what the run created or changed
// for source, and how many more it left as they were before the run. A
// skill counts once however many of its files were written, and changed
// when one of them did. A file created and then removed again does not
// count.
func importWrittenCounts(entries []importPreviewEntry, source string, dirs map[spec.Kind]string) (written importKindCounts, unchanged int) {
	type unit struct {
		kind    spec.Kind
		changed bool
	}
	units := map[string]*unit{}
	for _, e := range entries {
		if !slices.Contains(e.sources, source) || !e.existed && e.after == nil {
			continue
		}
		kind, key := importSummaryUnit(e.path, dirs)
		u, ok := units[key]
		if !ok {
			u = &unit{kind: kind}
			units[key] = u
		}
		u.changed = u.changed || !e.existed || e.after == nil || !bytes.Equal(e.before, e.after)
	}
	written = importKindCounts{}
	for _, u := range units {
		if u.changed {
			written[u.kind]++
		} else {
			unchanged++
		}
	}
	return written, unchanged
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
