package cli

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// cursorDroppedHookEvent returns the event of a hook that reaches Cursor
// and that sync leaves out of `.cursor/hooks.json`, as the Cursor
// emitter decides it, or "".
func cursorDroppedHookEvent(e spec.Entry, targets []string) string {
	if !slices.Contains(targets, "cursor") || !e.EmitsTo("cursor") {
		return ""
	}
	native, reason := e.NativeHook("cursor")
	if reason != "" {
		return ""
	}
	return cursor.DroppedHookEvent(adapters.TargetHook("cursor", native))
}

// cursorRunsClaudeCopy reports whether Cursor runs the Claude Code copy
// of e that sync writes to `.claude/settings.json`.
func cursorRunsClaudeCopy(e spec.Entry, targets []string) bool {
	if !slices.Contains(targets, "claude") || !e.EmitsTo("claude") {
		return false
	}
	native, reason := e.NativeHook("claude")
	if reason != "" {
		return false
	}
	event, _ := native.Meta["event"].(string)
	return cursor.RunsClaudeHookEvent(event)
}

// lintCursorHookEvents flags a hook that reaches Cursor on an event
// `.cursor/hooks.json` does not have, so sync leaves it out there
// (LINT070, warning). Validate passes it when another target knows the
// event.
func lintCursorHookEvents(hooks []spec.Entry, targets []string) []lintFinding {
	var out []lintFinding
	for _, h := range hooks {
		event := cursorDroppedHookEvent(h, targets)
		// An event no target the hook reaches knows is validate's
		// unknown hook event error already.
		if event == "" || !knownHookEventFor(h, hookTargetsFor(h, targets)) {
			continue
		}
		message := fmt.Sprintf("Hook %q reaches cursor with event %s, which .cursor/hooks.json does not have, so sync leaves it out there. Use on: with a portable event, set x-cursor.event, or add target-exclude: cursor", h.Name, event)
		if cursorRunsClaudeCopy(h, targets) {
			message += ". " + cursor.ClaudeCopyNote
		}
		out = append(out, lintFinding{Code: "LINT070", Severity: lintWarn, Path: h.Path, Message: message})
	}
	return out
}
