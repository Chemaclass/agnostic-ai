package cli

import (
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/config"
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

// lintCursorHookEvents flags a hook that reaches Cursor on an event
// `.cursor/hooks.json` does not have, so sync leaves it out there
// (LINT070, warning). Validate passes it when another target knows the
// event. cfg is the project config, so a moved or unmanaged Claude Code
// settings file counts; nil, for the user scope, keeps the default one.
func lintCursorHookEvents(cfg *config.Config, hooks []spec.Entry, targets []string) []lintFinding {
	copyCfg := &config.Config{Targets: targets}
	if cfg != nil {
		copyCfg = &config.Config{Targets: targets, Outputs: cfg.Outputs, Sync: cfg.Sync}
	}
	var out []lintFinding
	for _, h := range hooks {
		event := cursorDroppedHookEvent(h, targets)
		// An event no target the hook reaches knows is validate's
		// unknown hook event error already.
		if event == "" || !knownNativeHookEvent(h, hookTargetsFor(h, targets)) {
			continue
		}
		message := fmt.Sprintf("Hook %q reaches cursor with event %s, which .cursor/hooks.json does not have, so sync leaves it out there. Use on: with a portable event, set x-cursor.event, or add target-exclude: cursor", h.Name, event)
		if adapters.CursorRunsClaudeCopy(copyCfg, h) {
			message += ". " + cursor.ClaudeCopyNote
		}
		out = append(out, lintFinding{Code: "LINT070", Severity: lintWarn, Path: h.Path, Message: message})
	}
	return out
}

// knownNativeHookEvent reports whether one of targets knows the event of
// h as sync resolves it there: a portable hook's `on:` translated, then
// its `x-<target>` overrides applied.
func knownNativeHookEvent(h spec.Entry, targets []string) bool {
	return slices.ContainsFunc(targets, func(target string) bool {
		native, reason := h.NativeHook(target)
		if reason != "" {
			return false
		}
		event, _ := adapters.TargetHook(target, native).Meta["event"].(string)
		return knownHookEvent([]string{target}, event)
	})
}
