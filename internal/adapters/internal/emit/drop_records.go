package emit

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// DropRecord is one buffered capability warning or coverage note for one
// target, with the sentence a plain sync prints for it.
type DropRecord struct {
	Target     string
	Kind       spec.Kind
	Count      int
	Message    string
	Suggestion string
}

// projectNoteTarget names the source of a project-wide note, which
// belongs to no target.
const projectNoteTarget = "agnostic-ai"

func warningDropRecord(p pendingWarn) DropRecord {
	return DropRecord{Target: p.target, Kind: p.kind, Count: p.count,
		Message: fmt.Sprintf("%d %s unsupported by %s", p.count, pluralizeKind(p.kind, p.count), p.target), Suggestion: capabilityWarningFix}
}

func gapDropRecord(p pendingNote) DropRecord {
	return DropRecord{Target: p.target, Kind: p.kind, Count: p.count,
		Message: gapNoteText(p.kind, p.count, p.via, []string{p.target})}
}

func fieldDropRecord(p pendingFieldNote) DropRecord {
	return DropRecord{Target: p.target, Kind: p.kind, Count: p.count,
		Message: fmt.Sprintf("%s (%s)", fieldNoteText(p.kind, p.field, p.count, []string{p.target}), p.reason), Suggestion: p.suggestion}
}

func surfaceDropRecord(p pendingSurfaceNote) DropRecord {
	return DropRecord{Target: p.target, Kind: p.kind, Count: p.count,
		Message: fmt.Sprintf("%s (%s)", surfaceNoteText(p.kind, p.count, p.surface, []string{p.target}), p.reason)}
}

// PendingCapabilityWarnings returns one record per buffered (target,
// kind) warning, in buffer order, without clearing the buffer.
func (collector *Notes) PendingCapabilityWarnings() []DropRecord {
	warnings := &collector.buffer().warnings
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	var out []DropRecord
	seen := map[string]bool{}
	for _, p := range warnings.pending {
		key := p.target + "\x00" + string(p.kind)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, warningDropRecord(p))
	}
	return out
}

func PendingCapabilityWarnings() []DropRecord {
	return (*Notes)(nil).PendingCapabilityWarnings()
}

// PendingCoverageNotes returns one record per buffered coverage note,
// deduplicated as the flush does, without clearing the buffers. A
// project-wide note carries no kind or count.
func (collector *Notes) PendingCoverageNotes() []DropRecord {
	coverage := &collector.buffer().coverage
	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	coverage.pruneFieldNotesLocked()
	var out []DropRecord
	seen := map[string]bool{}
	add := func(key string, r DropRecord) {
		if !seen[key] {
			seen[key] = true
			out = append(out, r)
		}
	}
	for _, p := range coverage.pending {
		add("gap\x00"+p.target+"\x00"+string(p.kind)+"\x00"+p.via, gapDropRecord(p))
	}
	for _, p := range coverage.pendingField {
		add("field\x00"+p.target+"\x00"+string(p.kind)+"\x00"+p.field+"\x00"+p.reason, fieldDropRecord(p))
	}
	for _, p := range coverage.pendingSurface {
		add("surface\x00"+p.target+"\x00"+string(p.kind)+"\x00"+p.surface+"\x00"+p.reason, surfaceDropRecord(p))
	}
	// Project notes carry no target to order by, and adapters append
	// them concurrently, so sort them for a stable output.
	texts := slices.Clone(coverage.pendingText)
	slices.Sort(texts)
	for _, text := range texts {
		add("text\x00"+text, coverage.textDropRecordLocked(text))
	}
	return out
}

func PendingCoverageNotes() []DropRecord {
	return (*Notes)(nil).PendingCoverageNotes()
}
