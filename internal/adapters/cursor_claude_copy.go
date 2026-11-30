package adapters

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// CursorRunsClaudeCopy reports whether Cursor runs the Claude Code copy
// of the hook spec source: cfg syncs claude, and the Claude Code emitter
// writes a command handler for it on an event Cursor runs from Claude
// Code's settings files. It resolves the spec for Claude Code the way
// sync does, so `x-claude` overrides and a missing handler count.
func CursorRunsClaudeCopy(cfg *config.Config, source spec.Entry) bool {
	if cfg == nil || !slices.Contains(cfg.Targets, "claude") {
		return false
	}
	hooks := emit.TargetHooks("claude", spec.Bundle{Hooks: []spec.Entry{source}}.HooksFor("claude"))
	if len(hooks) == 0 {
		return false
	}
	event, _ := hooks[0].Meta["event"].(string)
	return cursor.RunsClaudeHookEvent(event) && len(claude.CommandHandlers(hooks[0])) > 0
}

// claudeHookCopyBySource answers CursorRunsClaudeCopy for a hook the
// Cursor adapter holds, resolved for Cursor, by finding its source spec
// in sources by path and name.
func claudeHookCopyBySource(cfg *config.Config, sources []spec.Entry) func(spec.Entry) bool {
	return func(h spec.Entry) bool {
		for _, source := range sources {
			if source.Path == h.Path && source.Name == h.Name {
				return CursorRunsClaudeCopy(cfg, source)
			}
		}
		return false
	}
}

// CursorWritesHook reports whether Cursor's hooks file holds its own
// copy of the hook spec source, resolved for Cursor the way sync does.
func CursorWritesHook(cfg *config.Config, source spec.Entry) bool {
	if cfg == nil || !slices.Contains(cfg.Targets, "cursor") {
		return false
	}
	hooks := emit.TargetHooks("cursor", spec.Bundle{Hooks: []spec.Entry{source}}.HooksFor("cursor"))
	return len(hooks) > 0 && cursor.WritesHook(hooks[0])
}

// cursorHookCopyBySource answers CursorWritesHook for a hook resolved for
// Claude Code by finding its source spec in sources. A hook with no
// source there is trusted to reach Cursor as its portable event says.
func cursorHookCopyBySource(cfg *config.Config, sources []spec.Entry) func(spec.Entry) bool {
	return func(h spec.Entry) bool {
		for _, source := range sources {
			if source.Path == h.Path && source.Name == h.Name {
				return CursorWritesHook(cfg, source)
			}
		}
		return true
	}
}
