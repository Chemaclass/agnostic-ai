package cline

import (
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HookScriptPath is the script sync writes the hooks of event to, or ""
// when event is not one of the file names Cline looks for.
func HookScriptPath(cfg *config.Config, event string) string {
	canonical := CanonicalHookEvent(event)
	if canonical == "" {
		return ""
	}
	return filepath.Join(emit.OutputHooksDir(cfg, target, defaultHooksDir), canonical)
}

// CanonicalHookEvent is the Cline event a spec's event name lands on,
// folded as Cline's own lookup folds it, or "" for a name Cline lacks.
func CanonicalHookEvent(event string) string {
	return clineHookEventByKey[strings.ToLower(strings.TrimSpace(event))]
}

// HookScript renders the event script sync writes for h alone, without
// the provenance comment, or "" when h has no command.
func HookScript(h spec.Entry) string {
	cmds := emit.HookCommands(h.Meta["command"])
	if len(cmds) == 0 {
		return ""
	}
	commands := make([]hookCommand, len(cmds))
	for i, cmd := range cmds {
		commands[i] = hookCommand{command: emit.WrapPortableHook(h, target, emit.ShellHookCommand(cmd, target, h.Meta)), tools: h.FilteredTools(target)}
	}
	return hookScript(commands)
}

func (Adapter) HooksFile(cfg *config.Config, _, event string) string {
	return HookScriptPath(cfg, event)
}

func (Adapter) HookRunHandlers(cfg *config.Config, h spec.Entry, _ *emit.Notes) ([]hookrun.Handler, error) {
	// The script for h alone. Sync joins every spec on this event.
	event, _ := h.Meta["event"].(string)
	path, script := HookScriptPath(cfg, event), HookScript(h)
	if path == "" || script == "" {
		return nil, nil
	}
	return []hookrun.Handler{{Command: filepath.ToSlash(path), Script: script}}, nil
}
