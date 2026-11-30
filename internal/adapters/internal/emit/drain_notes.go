package emit

import (
	"io"
	"sync/atomic"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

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
	coverage := &collector.buffer().coverage
	warnings := &collector.buffer().warnings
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

func DrainNotes() []Note {
	return (*Notes)(nil).DrainNotes()
}

// SetAsideNotes silences Warner and stashes every buffered capability
// warning and coverage note, for a capture that re-runs adapters after
// the real emission. The returned func drops whatever the capture
// buffered and restores the stash and Warner, so the sync summary reports
// the real emission once. Not safe to call while adapters emit
// concurrently.
func SetAsideNotes() (restore func()) {
	warner := Warner()
	SetWarner(io.Discard)

	capabilityWarnState.mu.Lock()
	warns := capabilityWarnState.pending
	capabilityWarnState.pending = nil
	capabilityWarnState.mu.Unlock()

	coverageNoteState.mu.Lock()
	gaps := coverageNoteState.pending
	fields := coverageNoteState.pendingField
	surfaces := coverageNoteState.pendingSurface
	texts := coverageNoteState.pendingText
	environmentFields := coverageNoteState.environmentFields
	omitted := coverageNoteState.omitted
	coverageNoteState.omitted = nil
	coverageNoteState.pending = nil
	coverageNoteState.pendingField = nil
	coverageNoteState.pendingSurface = nil
	coverageNoteState.pendingText = nil
	coverageNoteState.environmentFields = nil
	coverageNoteState.mu.Unlock()

	return func() {
		capabilityWarnState.mu.Lock()
		capabilityWarnState.pending = warns
		capabilityWarnState.mu.Unlock()

		coverageNoteState.mu.Lock()
		coverageNoteState.pending = gaps
		coverageNoteState.pendingField = fields
		coverageNoteState.pendingSurface = surfaces
		coverageNoteState.pendingText = texts
		coverageNoteState.environmentFields = environmentFields
		coverageNoteState.omitted = omitted
		coverageNoteState.mu.Unlock()

		SetWarner(warner)
	}
}

var notesSkipped atomic.Bool

// SkipNotes makes the coverage notes, and the skill field checks that
// raise them, no-ops until the returned func runs, for a caller that
// renders outputs and never reads the notes. Rendering a skill twice to
// find dropped fields is a large share of a capture. The record of
// entries a target left out still updates.
func SkipNotes() (restore func()) {
	prev := notesSkipped.Swap(true)
	return func() { notesSkipped.Store(prev) }
}
