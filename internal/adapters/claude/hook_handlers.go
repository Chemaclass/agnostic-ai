package claude

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claudehooks"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var nativeHookHandlerKeys = []string{"if", "once", "async", "asyncRewake", "shell"}

func (Adapter) NativeHookHandlerKeys() []string { return nativeHookHandlerKeys }

// Claude's non-command handlers share filters and timeout fields, but
// never inherit command-only options such as args, shell, or async.
func hookHandlers(h spec.Entry) []claudehooks.CommandEntry {
	return hookHandlersWithSession(nil, h)
}

func hookHandlersWithSession(sess *emit.Session, h spec.Entry, collectors ...*emit.Notes) []claudehooks.CommandEntry {
	notes := emit.FirstNotes(collectors)
	meta := h.Meta
	kind, _ := meta["type"].(string)
	if kind == "" {
		kind = "command"
	}
	base := claudehooks.CommandEntry{Type: kind, Timeout: hookIntMeta(meta, "timeout"), Once: emit.HookBoolMeta(meta, "once")}
	base.StatusMessage, _ = meta["statusMessage"].(string)
	base.If, _ = meta["if"].(string)
	base.OnFailure = onFailure(meta)
	switch kind {
	case "command":
		base.Args = emit.StringSlice(meta["args"])
		base.Async = emit.HookBoolMeta(meta, "async")
		base.AsyncRewake = emit.HookBoolMeta(meta, "asyncRewake")
		base.Shell, _ = meta["shell"].(string)
		var handlers []claudehooks.CommandEntry
		for _, command := range emit.HookCommands(meta["command"]) {
			handler := base
			handler.Command = sess.RewriteHookPath(command, target, meta)
			// The wrapper runs a command line, so args fold in.
			if h.WrapsCommand(target) {
				handler.Command, handler.Args = emit.WrapPortableHook(h, target, sess.ShellHookCommand(command, target, meta)), nil
			}
			handlers = append(handlers, handler)
		}
		return handlers
	case "http":
		base.URL, _ = meta["url"].(string)
		if base.URL == "" {
			return nil
		}
		base.Headers = emit.StringMap(meta["headers"])
		base.AllowedEnvVars = emit.StringSlice(meta["allowedEnvVars"])
	case "mcp_tool":
		base.Server, _ = meta["server"].(string)
		base.Tool, _ = meta["tool"].(string)
		if base.Server == "" || base.Tool == "" {
			return nil
		}
		base.Input, _ = meta["input"].(map[string]any)
	case "prompt":
		base.Prompt, _ = meta["prompt"].(string)
		if base.Prompt == "" {
			return nil
		}
		base.Model, _ = meta["model"].(string)
		base.ContinueOnBlock = emit.HookBoolMeta(meta, "continueOnBlock")
	default:
		notes.FieldNoOp(target, spec.KindHook, "type", 1, "supported hook handlers are command, http, mcp_tool, and prompt")
		return nil
	}
	return []claudehooks.CommandEntry{base}
}

// CommandHandlers returns the command handlers sync writes for h.
func CommandHandlers(h spec.Entry) []claudehooks.CommandEntry {
	if kind, _ := h.Meta["type"].(string); kind != "" && kind != "command" {
		return nil
	}
	return hookHandlers(h)
}

// HandlersOfType returns the handlers sync writes for h when its type,
// command by default, is one of kinds, and none otherwise.
func HandlersOfType(h spec.Entry, kinds ...string) []claudehooks.CommandEntry {
	kind, _ := h.Meta["type"].(string)
	if kind == "" {
		kind = "command"
	}
	if !slices.Contains(kinds, kind) {
		return nil
	}
	return hookHandlers(h)
}

// SettingsFilePath is the settings file sync writes hooks to.
func SettingsFilePath(cfg *config.Config) string {
	return filepath.Join(emit.OutputDir(cfg, target, defaultDir), "settings.json")
}

// NoteFailClosedNoOps reports ignored failClosed options on hooks that reach Claude settings.
func NoteFailClosedNoOps(hooks []spec.Entry, collectors ...*emit.Notes) {
	notes := emit.FirstNotes(collectors)
	count := 0
	for _, h := range hooks {
		if !emit.HookBoolMeta(h.Meta, "failClosed") {
			continue
		}
		event, _ := h.Meta["event"].(string)
		kind, _ := h.Meta["type"].(string)
		if kind == "" {
			kind = "command"
		}
		handler := claudehooks.CommandEntry{Type: kind, Async: emit.HookBoolMeta(h.Meta, "async"), AsyncRewake: emit.HookBoolMeta(h.Meta, "asyncRewake")}
		if failClosedIgnored(event, handler) {
			count++
		}
	}
	notes.FieldNoOp(target, spec.KindHook, "failClosed", count,
		"Claude Code ignores onFailure for Stop, SubagentStop, TaskCompleted, TeammateIdle, and async or asyncRewake command hooks; use a synchronous PreToolUse or UserPromptSubmit hook for a failure gate")
}

func failClosedIgnored(event string, handler claudehooks.CommandEntry) bool {
	switch event {
	case "Stop", "SubagentStop", "TaskCompleted", "TeammateIdle":
		return true
	default:
		return handler.Type == "command" && (handler.Async || handler.AsyncRewake)
	}
}

func onFailure(meta map[string]any) string {
	if emit.HookBoolMeta(meta, "failClosed") {
		return "block"
	}
	native, _ := emit.CustomTargetMeta(meta, target)
	value, _ := native["onFailure"].(string)
	return value
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return SettingsFilePath(cfg)
}

func (Adapter) HookRunHandlers(_ *config.Config, h spec.Entry, _ *emit.Notes) ([]hookrun.Handler, error) {
	var out []hookrun.Handler
	for _, c := range CommandHandlers(h) {
		out = append(out, hookrun.Handler{Command: c.Command, Args: c.Args, Shell: c.Shell, If: c.If, Timeout: time.Duration(c.Timeout) * time.Second, FailClosed: c.OnFailure == "block"})
	}
	return out, nil
}
