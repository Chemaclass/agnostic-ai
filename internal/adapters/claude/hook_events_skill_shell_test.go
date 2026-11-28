package claude

import (
	"slices"
	"testing"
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
