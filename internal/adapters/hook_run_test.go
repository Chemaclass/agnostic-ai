package adapters

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type hookRunTestAdapter struct{ Adapter }

func (hookRunTestAdapter) Name() string { return "hook-run-test" }

func (hookRunTestAdapter) HookRunHandlers(_ *config.Config, h spec.Entry, _ *emit.Notes) ([]hookrun.Handler, error) {
	command, _ := h.Meta["command"].(string)
	return []hookrun.Handler{{Command: command}}, nil
}

func (hookRunTestAdapter) HooksFile(_ *config.Config, hook, event string) string {
	return event + "/" + hook + ".json"
}

type hookRunDocumentTestAdapter struct{ Adapter }

func (hookRunDocumentTestAdapter) HookRunDocument(*config.Config, spec.Entry, *emit.Notes) ([]byte, error) {
	return []byte(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo declared"}]}]}}`), nil
}

func TestHookRun_UsesRegisteredHandlersAndFile(t *testing.T) {
	a := hookRunTestAdapter{registry["codebuddy"]}
	registry[a.Name()] = a
	t.Cleanup(func() { delete(registry, a.Name()) })
	hook := spec.Entry{Kind: spec.KindHook, Name: "ready", Meta: map[string]any{
		"event": "SessionStart", "command": "echo portable",
		"x-" + a.Name(): map[string]any{"command": "echo declared"},
	}}
	handlers, err := HookHandlers(DiscardNotes, &config.Config{}, a.Name(), hook)
	if err != nil || len(handlers) != 1 || handlers[0].Command != "echo declared" {
		t.Errorf("handlers = %+v, error = %v, want the declared handler", handlers, err)
	}
	if got := HookFile(&config.Config{}, a.Name(), hook.Name, "SessionStart"); got != "SessionStart/ready.json" {
		t.Errorf("hook file = %q, want SessionStart/ready.json", got)
	}
}

func TestHookRun_ParsesRegisteredNativeDocumentWithoutDirectHandlers(t *testing.T) {
	const target = "trae"
	old := registry[target]
	registry[target] = hookRunDocumentTestAdapter{old}
	t.Cleanup(func() { registry[target] = old })
	hook := spec.Entry{Kind: spec.KindHook, Name: "ready", Meta: map[string]any{
		"event": "SessionStart", "command": "echo portable",
	}}
	handlers, err := HookHandlers(DiscardNotes, &config.Config{}, target, hook)
	if err != nil || len(handlers) != 1 || handlers[0].Command != "echo declared" {
		t.Errorf("handlers = %+v, error = %v, want the handler from the native document", handlers, err)
	}
	if got := HookFile(&config.Config{}, target, hook.Name, "SessionStart"); got != "" {
		t.Errorf("hook file = %q, want none from an adapter without that method", got)
	}
}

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

	var warnings bytes.Buffer
	runNotes := NewNotes(&warnings)
	if _, err := HookHandlers(runNotes, &config.Config{}, "crush", hook); err != nil {
		t.Fatal(err)
	}
	runNotes.FlushCoverageNotes()
	if !strings.Contains(warnings.String(), "matcher") {
		t.Errorf("hook matcher note did not reach its writer: %q", &warnings)
	}
	if got := notes.PendingCoverageNotesCount(); got != 1 {
		t.Errorf("shared pending notes = %d, want the existing note alone", got)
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
