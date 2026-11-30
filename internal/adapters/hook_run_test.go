package adapters

import (
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestSyncedHookCommands_LeavesExistingNotes(t *testing.T) {
	notes := DefaultNotes()
	notes.ResetCoverageNotes()
	t.Cleanup(notes.ResetCoverageNotes)
	notes.Project("existing note")
	hook := spec.Entry{Kind: spec.KindHook, Name: "block-bash", Meta: map[string]any{
		"event": "PreToolUse", "matcher": "Bash", "command": "echo no",
	}}

	commands, ok := SyncedHookCommands(&config.Config{}, "crush", hook)
	if want := []string{"echo no"}; !ok || !slices.Equal(commands, want) {
		t.Errorf("commands = %q, supported = %t, want %q and true", commands, ok, want)
	}
	if got := notes.PendingCoverageNotesCount(); got != 1 {
		t.Errorf("pending notes = %d, want the existing note alone", got)
	}

	if _, err := HookHandlers(&config.Config{}, "crush", hook); err != nil {
		t.Fatal(err)
	}
	if got := notes.PendingCoverageNotesCount(); got != 2 {
		t.Errorf("pending notes = %d, want the existing note and the matcher note", got)
	}
}

func TestSyncedHookCommands_DiscardsCodexAliasDiagnostics(t *testing.T) {
	notes := DefaultNotes()
	notes.TakeResolvedAliases()
	t.Cleanup(func() { notes.TakeResolvedAliases() })
	hook := spec.Entry{Kind: spec.KindHook, Name: "ready", Meta: map[string]any{
		"event": "SessionStart", "command": "echo ready", "model": "sol",
		"x-codex": map[string]any{"timeout": 1},
	}}

	commands, ok := SyncedHookCommands(&config.Config{}, "codex", hook)
	if want := []string{"echo ready"}; !ok || !slices.Equal(commands, want) {
		t.Errorf("commands = %q, supported = %t, want %q and true", commands, ok, want)
	}
	if got := notes.TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("recorded aliases = %v, want none", got)
	}
}
