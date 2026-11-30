package cursor

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// hookEvents are the keys `.cursor/hooks.json` takes under `hooks`, as
// cursor.com/docs/hooks lists them. Cursor maps Claude Code names such
// as PreToolUse only where it reads Claude Code's own settings files
// (cursor.com/docs/reference/third-party-hooks), so they are not here.
var hookEvents = []string{
	"sessionStart", "sessionEnd",
	"preToolUse", "postToolUse", "postToolUseFailure",
	"subagentStart", "subagentStop",
	"beforeShellExecution", "afterShellExecution",
	"beforeMCPExecution", "afterMCPExecution",
	"beforeReadFile", "afterFileEdit",
	"beforeSubmitPrompt",
	"preCompact", "stop",
	"afterAgentResponse", "afterAgentThought",
	"beforeTabFileRead", "afterTabFileEdit",
	"workspaceOpen",
}

// HookEvents lists the events sync writes to `.cursor/hooks.json`, so
// `validate`, `lint`, and `hook run` read the list sync does.
func HookEvents() []string { return slices.Clone(hookEvents) }

// HasHookEvent reports whether `.cursor/hooks.json` takes event.
func HasHookEvent(event string) bool { return slices.Contains(hookEvents, event) }

// claudeHookEvents are the Claude Code events Cursor runs from
// `.claude/settings.json` while its third-party hooks setting is on,
// which it is by default (cursor.com/docs/reference/third-party-hooks).
var claudeHookEvents = []string{
	"PreToolUse", "PostToolUse", "UserPromptSubmit", "Stop",
	"SubagentStop", "SessionStart", "SessionEnd", "PreCompact",
}

// RunsClaudeHookEvent reports whether Cursor runs a Claude Code hook on
// event from Claude Code's settings files.
func RunsClaudeHookEvent(event string) bool { return slices.Contains(claudeHookEvents, event) }

// ClaudeCopyNote says that Cursor still runs the Claude Code copy of a
// hook sync leaves out of its own hooks file.
const ClaudeCopyNote = "Cursor runs the Claude Code copy from .claude/settings.json while its third-party hooks setting is on"

// DroppedHookEvent returns the event of h, a hook already resolved for
// Cursor, when sync would write a handler for it but leaves it out
// because Cursor has no such event. It returns "" for a hook sync
// writes, and for one with no handler.
func DroppedHookEvent(h spec.Entry) string {
	event, _ := h.Meta["event"].(string)
	if event == "" || HasHookEvent(event) {
		return ""
	}
	if kind, _ := h.Meta["type"].(string); kind == "prompt" {
		if prompt, _ := h.Meta["prompt"].(string); prompt == "" {
			return ""
		}
		return event
	}
	if len(emit.HookCommands(h.Meta["command"])) == 0 {
		return ""
	}
	return event
}

// reportDroppedHookEvents reports each hook sync leaves out of the hooks
// file for its event, under the on-unsupported policy.
func reportDroppedHookEvents(cfg *config.Config, hooks []spec.Entry) error {
	for _, h := range hooks {
		event := DroppedHookEvent(h)
		if event == "" {
			continue
		}
		location := h.Path
		if location == "" {
			location = h.Name
		}
		message := fmt.Sprintf("%s: %s: hook %q skipped (Cursor has no %s event); use on: with a portable event, or set x-cursor.event", location, target, h.Name, event)
		switch cfg.OnUnsupported {
		case emit.OnUnsupportedError:
			return fmt.Errorf("%s", message)
		case emit.OnUnsupportedSilent:
			continue
		default:
			emit.NoteCoverageGap(target, spec.KindHook, 1, fmt.Sprintf("%s: Cursor has no %s event, so sync leaves hook %q out of %s; use on: with a portable event, or set x-cursor.event", location, event, h.Name, emit.OutputHooksFile(cfg, target, defaultHooksFile)))
			emit.NoteEntryOmitted(target, spec.KindHook, h.Name)
		}
	}
	return nil
}
