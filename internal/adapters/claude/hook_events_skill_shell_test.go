package claude

import (
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Claude Code 2.1.332 lists PreSkillShellCommand with the events that
// take command, http and mcp_tool handlers but no prompt handler, and
// with the events that evaluate `if`.
func TestHookEvents_PreSkillShellCommandTakesNoPromptHandler(t *testing.T) {
	types, ok := hookEventHandlerTypes["PreSkillShellCommand"]
	if !ok {
		t.Fatal("PreSkillShellCommand must be a known event")
	}
	if slices.Contains(types, "prompt") || !slices.Contains(types, "command") || !slices.Contains(types, "mcp_tool") {
		t.Errorf("handlers = %v, want command, http and mcp_tool only", types)
	}
	if !hookIfEvents["PreSkillShellCommand"] {
		t.Error("`if` is evaluated on PreSkillShellCommand")
	}
	if !slices.Contains(hookEventLifecycleOrder, "PreSkillShellCommand") {
		t.Error("PreSkillShellCommand must have a place in the lifecycle order")
	}
}

// A prompt handler there is not inert: Claude Code blocks the command.
// The note must say so and stay apart from the plain no-op note.
func TestNoteHookEventNoOps_PromptOnPreSkillShellCommandBlocks(t *testing.T) {
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	NoteHookEventNoOps([]spec.Entry{{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"event": "PreSkillShellCommand", "type": "prompt", "prompt": "Is this safe?",
	}}})
	emit.FlushCoverageNotes()
	got := buf.String()
	if !strings.Contains(got, "blocks every injected command") || strings.Contains(got, "runs prompt hooks only on") {
		t.Errorf("want the blocking note alone, got: %s", got)
	}
}
