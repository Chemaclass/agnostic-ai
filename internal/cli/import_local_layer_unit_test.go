package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestHookOwners_ResolvesTheOwnerWithoutRecordingModelAliases(t *testing.T) {
	notes := adapters.DefaultNotes()
	notes.TakeResolvedAliases()
	t.Cleanup(func() { notes.TakeResolvedAliases() })
	hook := spec.Entry{Kind: spec.KindHook, Name: "ready", Meta: map[string]any{
		"event": "SessionStart", "command": "echo ready", "model": "sol",
		"x-codex": map[string]any{"timeout": 1},
	}}
	owners := newHookOwners([]spec.Entry{hook}, &config.Config{})

	if got := owners.owner("codex", "sessionstart", "", hookCommandKey("echo ready")); got != hook.Name {
		t.Errorf("hook owner = %q, want %q", got, hook.Name)
	}
	if got := notes.TakeResolvedAliases(); len(got) != 0 {
		t.Errorf("predicting hook ownership recorded model aliases: %v", got)
	}
}
