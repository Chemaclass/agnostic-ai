package claude

import (
	"maps"
	"slices"
	"strconv"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// hookEventHandlerTypes lists the handler types each event runs, from
// code.claude.com/docs/en/hooks. Agent handlers are never written.
var hookEventHandlerTypes = func() map[string][]string {
	groups := []struct {
		types  []string
		events []string
	}{
		{[]string{"command", "http", "mcp_tool", "prompt"}, []string{
			"PermissionDenied", "PermissionRequest", "PostToolBatch", "PostToolUse", "PostToolUseFailure", "PreToolUse",
			"Stop", "SubagentStop", "TaskCompleted", "TaskCreated", "TeammateIdle", "UserPromptExpansion", "UserPromptSubmit",
		}},
		{[]string{"command", "http", "mcp_tool"}, []string{
			"ConfigChange", "CwdChanged", "DirectoryAdded", "Elicitation", "ElicitationResult", "FileChanged",
			"InstructionsLoaded", "MessageDisplay", "Notification", "PostCompact", "PostModelSwitch", "PreCompact",
			"PreModelSwitch", "PreSkillShellCommand", "SessionEnd", "StopFailure", "SubagentStart", "WorktreeCreate", "WorktreeRemove",
		}},
		{[]string{"command", "mcp_tool"}, []string{"SessionStart"}},
		{[]string{"command"}, []string{"Setup"}},
	}
	out := map[string][]string{}
	for _, g := range groups {
		for _, event := range g.events {
			out[event] = g.types
		}
	}
	return out
}()

func (Adapter) HookEvents() []string { return slices.Sorted(maps.Keys(hookEventHandlerTypes)) }

// hookIfEvents are the tool events where Claude Code evaluates `if`;
// on any other event a hook that sets it never runs.
var hookIfEvents = map[string]bool{
	"PreToolUse": true, "PostToolUse": true, "PostToolUseFailure": true, "PermissionRequest": true, "PermissionDenied": true,
	"PreSkillShellCommand": true,
}

// NoteHookEventNoOps reports hooks on a known event that cannot run
// their handler type or `if` filter. The hook is still written.
func NoteHookEventNoOps(hooks []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	var prompt, skillPrompt, http, mcpTool, ifs int
	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		types, known := hookEventHandlerTypes[event]
		if !known {
			continue
		}
		kind, _ := h.Meta["type"].(string)
		if kind == "" {
			kind = "command"
		}
		if !slices.Contains(types, kind) {
			switch kind {
			case "prompt":
				if event == "PreSkillShellCommand" {
					skillPrompt++
				} else {
					prompt++
				}
			case "http":
				http++
			case "mcp_tool":
				mcpTool++
			}
		}
		if cond, _ := h.Meta["if"].(string); cond != "" && !hookIfEvents[event] {
			ifs++
		}
	}
	notes.FieldNoOp(target, spec.KindHook, "type", prompt,
		"Claude Code runs prompt hooks only on tool, permission, prompt, Stop, SubagentStop, Task, and TeammateIdle events; use a command hook instead")
	// "If you configure a prompt or agent hook on this event, Claude Code
	// can't run it and blocks" the command, so this is not a no-op.
	if skillPrompt > 0 {
		notes.Project("claude: " + strconv.Itoa(skillPrompt) + " prompt hook(s) on PreSkillShellCommand cannot run there, and Claude Code blocks every injected command they match; use a command hook instead")
	}
	notes.FieldNoOp(target, spec.KindHook, "type", http,
		"Claude Code runs http hooks on every event except SessionStart and Setup; use a command hook there")
	notes.FieldNoOp(target, spec.KindHook, "type", mcpTool,
		"Claude Code always skips mcp_tool hooks on Setup; use a command hook there")
	notes.FieldNoOp(target, spec.KindHook, "if", ifs,
		"Claude Code evaluates `if` only on PreToolUse, PostToolUse, PostToolUseFailure, PermissionRequest, PermissionDenied, and PreSkillShellCommand, and never runs a hook that sets it on another event; remove `if` or move the hook to a tool event")
}
