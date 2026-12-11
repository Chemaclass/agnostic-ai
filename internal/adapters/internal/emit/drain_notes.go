package emit

import "github.com/chemaclass/agnostic-ai/internal/spec"

// NoteShape names which buffered report a Note came from.
type NoteShape string

const (
	// NoteUnsupportedKind is a capability warning: the target has no
	// native surface for the spec kind at all.
	NoteUnsupportedKind NoteShape = "unsupported-kind"
	// NoteGap is a coverage gap: the entry reaches the target only via
	// Reason (a config key or a source-dir-only explanation).
	NoteGap NoteShape = "gap"
	// NoteField is a field no-op: the entry emits, Field has no effect.
	NoteField NoteShape = "field"
	// NoteSurface is a surface gap: the entry emits and one of the
	// target's own surfaces ignores it.
	NoteSurface NoteShape = "surface"
)

// Note is one buffered capability warning or coverage note in
// structured form, for callers that attribute notes to a single spec
// instead of printing the grouped sync summary.
type Note struct {
	Shape   NoteShape
	Target  string
	Kind    spec.Kind
	Field   string
	Surface string
	Reason  string
}

// DrainNotes returns every buffered capability warning and coverage
// note in recording order, then clears all buffers so nothing prints
// on a later flush. Project-wide notes belong to no target and are
// discarded. Returns nil when nothing is pending.
func (collector *Notes) DrainNotes() []Note {
	if !collector.Records() {
		return nil
	}
	coverage := &collector.coverage
	warnings := &collector.warnings
	var out []Note
	warnings.mu.Lock()
	for _, p := range warnings.pending {
		out = append(out, Note{Shape: NoteUnsupportedKind, Target: p.target, Kind: p.kind})
	}
	warnings.pending = nil
	warnings.mu.Unlock()

	coverage.mu.Lock()
	defer coverage.mu.Unlock()
	for _, p := range coverage.pending {
		out = append(out, Note{Shape: NoteGap, Target: p.target, Kind: p.kind, Reason: p.via})
	}
	for _, p := range coverage.pendingField {
		out = append(out, Note{Shape: NoteField, Target: p.target, Kind: p.kind, Field: p.field, Reason: p.reason})
	}
	for _, p := range coverage.pendingSurface {
		out = append(out, Note{Shape: NoteSurface, Target: p.target, Kind: p.kind, Surface: p.surface, Reason: p.reason})
	}
	coverage.pending = nil
	coverage.pendingField = nil
	coverage.pendingSurface = nil
	coverage.pendingText = nil
	return out
}
