package emit

import "github.com/chemaclass/agnostic-ai/internal/spec"

// Notes is where a preparation step records its coverage notes, omitted
// entries and resolved model aliases. A nil *Notes records into the
// package buffers that sync flushes. DiscardNotes drops all of them, so
// a read-only prediction, such as the bundle validate asks about, writes
// no global a running sync could flush.
type Notes struct {
	discard bool
	// codexGlob keeps codex's glob fallback notes, which no other sink
	// records: sync reads them from the bytes a run writes, not from
	// codex's preparation, so a file another target wins notes nothing.
	codexGlob bool
}

// DiscardNotes is the Notes of a session that only predicts.
var DiscardNotes = &Notes{discard: true}

// Records reports whether n keeps what it is handed.
func (n *Notes) Records() bool { return n == nil || !n.discard }

// FieldNoOp is NoteFieldNoOp into n.
func (n *Notes) FieldNoOp(target string, kind spec.Kind, field string, count int, reason string) {
	if n.Records() {
		NoteFieldNoOp(target, kind, field, count, reason)
	}
}

// EntryOmitted is NoteEntryOmitted into n.
func (n *Notes) EntryOmitted(target string, kind spec.Kind, name string) {
	if n.Records() {
		NoteEntryOmitted(target, kind, name)
	}
}

// CoverageGap is NoteCoverageGap into n.
func (n *Notes) CoverageGap(target string, kind spec.Kind, count int, via string) {
	if n.Records() {
		NoteCoverageGap(target, kind, count, via)
	}
}

// SurfaceGap is NoteSurfaceGap into n.
func (n *Notes) SurfaceGap(target string, kind spec.Kind, count int, surface, reason string) {
	if n.Records() {
		NoteSurfaceGap(target, kind, count, surface, reason)
	}
}

// Project is NoteProject into n.
func (n *Notes) Project(text string) {
	if n.Records() {
		NoteProject(text)
	}
}

// SharedVars is NoteSharedVars into n.
func (n *Notes) SharedVars(path string, readers []string, kind spec.Kind, bodies []string, vals map[string]string, contested []string) {
	if n.Records() {
		NoteSharedVars(path, readers, kind, bodies, vals, contested)
	}
}

func (s *Session) NotesForPath(path string) *Notes {
	if s.IsUnmanaged(path) {
		return DiscardNotes
	}
	return s.Notes()
}

// CodexGlobFallback records codex's glob fallback note text when n keeps
// such notes.
func (n *Notes) CodexGlobFallback(text string) {
	if n != nil && n.codexGlob {
		NoteTargetText("codex", spec.KindRule, 1, text)
	}
}
