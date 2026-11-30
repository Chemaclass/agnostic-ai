package adapters

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// SettingsModel returns the model sync writes for target from the
// settings entries: the last one that resolves a string for it.
func SettingsModel(entries []spec.Entry, target string) string {
	return emit.DiscardNotes.SettingsModel(entries, target)
}

// EscapeTOMLBasic escapes s for a TOML basic string.
func EscapeTOMLBasic(s string) string { return emit.EscapeTOMLBasic(s) }

// NoteSettingsFieldNoOp buffers a coverage note that count settings
// specs carry field, which target does not write.
func NoteSettingsFieldNoOp(target, field string, count int, reason string, collectors ...*Notes) {
	emit.FirstNotes(collectors).FieldNoOp(target, spec.KindSettings, field, count, reason)
}

// NoteSettingsSurfaceGap buffers a coverage note that count settings
// specs reach target but not surface.
func NoteSettingsSurfaceGap(target string, count int, surface, reason string, collectors ...*Notes) {
	emit.FirstNotes(collectors).SurfaceGap(target, spec.KindSettings, count, surface, reason)
}
