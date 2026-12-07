package qwen

import (
	"maps"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func buildHooks(hooks []spec.Entry, collectors ...*emit.Notes) map[string]any {
	notes := emit.FirstNotes(collectors)
	byEvent := map[string][]map[string]any{}
	ignoredFailClosed := 0
	for _, h := range hooks {
		meta := emit.ResolveMeta(h.Meta, target)
		event, _ := meta["event"].(string)
		if !slices.Contains(HookEvents(), event) {
			if event != "" {
				notes.FieldNoOp(target, spec.KindHook, "event", 1, "unknown Qwen hook event "+event)
			}
			continue
		}
		handlers := hookHandlers(h, notes)
		if event == "" || len(handlers) == 0 {
			continue
		}
		ignoredFailClosed += applyFailClosed(h, meta, event, handlers)
		for _, handler := range handlers {
			if handler["type"] != "command" {
				continue
			}
			env, _ := handler["env"].(map[string]any)
			handler["env"] = emit.WithHookTarget(env, any(target))
		}
		definition := map[string]any{"hooks": handlers}
		if matcher, _ := meta["matcher"].(string); matcher != "" {
			definition["matcher"] = matcher
		}
		if sequential, ok := meta["sequential"].(bool); ok {
			definition["sequential"] = sequential
		}
		byEvent[event] = append(byEvent[event], definition)
	}
	notes.FieldNoOp(target, spec.KindHook, "failClosed", ignoredFailClosed,
		"Qwen Code applies onFailure to synchronous command and HTTP hooks on PreToolUse, PostToolUse, PostToolBatch, UserPromptSubmit, UserPromptExpansion, PreCompact, PermissionRequest, and TodoCreated only")
	out := map[string]any{}
	for event, definitions := range byEvent {
		out[event] = definitions
	}
	return out
}

// failureBlockEvents are where Qwen Code 0.29.4 turns a hook failure with
// `onFailure: "block"` into a blocking decision.
var failureBlockEvents = []string{"PreToolUse", "PostToolUse", "PostToolBatch", "UserPromptSubmit", "UserPromptExpansion", "PreCompact", "PermissionRequest", "TodoCreated"}

// applyFailClosed writes `onFailure: "block"` on each command and HTTP
// handler a portable `failClosed: true` produced, and returns how many
// handlers Qwen Code would ignore it on. A spec with raw `x-qwen.hooks`
// carries its own native keys.
func applyFailClosed(h spec.Entry, meta map[string]any, event string, handlers []map[string]any) int {
	if !emit.HookBoolMeta(meta, "failClosed") {
		return 0
	}
	if native, _ := h.Meta["x-qwen"].(map[string]any); native["hooks"] != nil {
		return 0
	}
	ignored := 0
	for _, handler := range handlers {
		kind, _ := handler["type"].(string)
		async, _ := handler["async"].(bool)
		if !slices.Contains(failureBlockEvents, event) || (kind != "command" && kind != "http") || async {
			ignored++
			continue
		}
		handler["onFailure"] = "block"
	}
	return ignored
}

func hookHandlers(h spec.Entry, collectors ...*emit.Notes) []map[string]any {
	notes := emit.FirstNotes(collectors)
	native, _ := h.Meta["x-qwen"].(map[string]any)
	if raw, exists := native["hooks"]; exists {
		return nativeHookHandlers(h, raw, notes)
	}
	meta := emit.ResolveMeta(h.Meta, target)
	if kind, _ := meta["type"].(string); kind != "" && kind != "command" {
		handler := map[string]any{"type": kind}
		switch kind {
		case "http":
			for _, key := range []string{"url", "headers", "allowedEnvVars", "timeout", "if", "name", "description", "statusMessage", "once"} {
				if value, ok := meta[key]; ok {
					handler[key] = value
				}
			}
		case "prompt":
			for _, key := range []string{"prompt", "model", "timeout", "name", "description", "statusMessage"} {
				if value, ok := meta[key]; ok {
					handler[key] = value
				}
			}
		default:
			notes.FieldNoOp(target, spec.KindHook, "type", 1, "unsupported hook handler "+kind)
			return nil
		}
		return []map[string]any{handler}
	}
	var handlers []map[string]any
	args := emit.HookArgs(target, meta)
	shell, _ := meta["shell"].(string)
	execShell := 0
	for _, command := range emit.HookCommands(meta["command"]) {
		handler := map[string]any{"type": "command"}
		switch {
		case len(args) == 0 || h.WrapsCommand(target):
			handler["command"] = emit.WrapPortableHook(h, target, emit.ShellHookCommand(command, target, meta))
		default:
			handler["command"] = emit.RewriteHookPath(command, target, meta)
			handler["args"] = slices.Clone(args)
			if shell != "" {
				execShell++
			}
		}
		if description, _ := meta["description"].(string); description != "" {
			handler["description"] = description
		}
		if name, _ := native["name"].(string); name != "" {
			handler["name"] = name
		}
		if env, ok := native["env"].(map[string]any); ok {
			handler["env"] = env
		}
		if value, ok := native["async"]; ok {
			handler["async"] = value
		}
		if timeout, ok := HookTimeout(h.Meta); ok {
			handler["timeout"] = timeout
		}
		handlers = append(handlers, handler)
	}
	noteExecShell(notes, execShell)
	return handlers
}

func noteExecShell(notes *emit.Notes, count int) {
	notes.FieldNoOp(target, spec.KindHook, "shell", count,
		"Qwen Code ignores shell once args is set: exec form runs the binary directly, with no shell")
}

// NoteUserHookShell reports the user-level hooks whose shell Qwen Code
// ignores in exec form, as the project file does.
func NoteUserHookShell(hooks []spec.Entry, notes *emit.Notes) {
	count := 0
	for _, h := range hooks {
		shell, _ := h.Meta["shell"].(string)
		if shell != "" && len(emit.HookArgs(target, h.Meta)) > 0 && !h.WrapsCommand(target) {
			count += len(emit.HookCommands(h.Meta["command"]))
		}
	}
	noteExecShell(notes, count)
}

func nativeHookHandlers(h spec.Entry, raw any, collectors ...*emit.Notes) []map[string]any {
	notes := emit.FirstNotes(collectors)
	var handlers []map[string]any
	entries, _ := raw.([]any)
	if typed, ok := raw.([]map[string]any); ok {
		for _, value := range typed {
			entries = append(entries, value)
		}
	}
	for _, raw := range entries {
		meta, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := meta["type"].(string)
		switch kind {
		case "command":
			command, _ := meta["command"].(string)
			if command == "" {
				continue
			}
			handler := maps.Clone(meta)
			handler["command"] = emit.WrapPortableHook(h, target, emit.RewriteHookPath(command, target, meta))
			if h.PortableDecision {
				// Qwen does not wait for a background handler, so its
				// decision would come too late to stop the tool call.
				delete(handler, "async")
			}
			handlers = append(handlers, handler)
		case "http", "prompt":
			handlers = append(handlers, maps.Clone(meta))
		default:
			notes.FieldNoOp(target, spec.KindHook, "type", 1, "unsupported native hook handler "+kind)
		}
	}
	return handlers
}

// millisecondTimeoutFloor is the smallest command hook timeout Qwen reads
// as milliseconds; below it the value is seconds.
const millisecondTimeoutFloor = 1000

// maxTimerMilliseconds is the longest delay a timer takes; above it Qwen's
// timer fires after 1 ms.
const maxTimerMilliseconds = 1<<31 - 1

// HookTimeout returns a command hook's timeout in the unit Qwen reads it
// in. The spec's seconds stay seconds below 1000; from 1000 up Qwen takes
// the number as milliseconds, so they are sent times 1000, capped at
// maxTimerMilliseconds (about 24.8 days). `x-qwen.timeout`
// goes out as written, since namespaced fields use native units.
func HookTimeout(meta map[string]any) (any, bool) {
	native, _ := meta["x-qwen"].(map[string]any)
	if timeout, exists := native["timeout"]; exists {
		return timeout, true
	}
	if timeout, ok := emit.IntField(meta, "timeout"); ok {
		if timeout >= millisecondTimeoutFloor {
			return min(timeout*1000, maxTimerMilliseconds), true
		}
		return timeout, true
	}
	return nil, false
}

func HookEvents() []string {
	return []string{"PreToolUse", "PostToolUse", "PostToolUseFailure", "PostToolBatch", "Notification", "UserPromptSubmit", "UserPromptExpansion", "SessionStart", "Stop", "MessageDisplay", "SubagentStart", "SubagentStop", "PreCompact", "PostCompact", "SessionEnd", "SessionDelete", "PermissionRequest", "PermissionDenied", "StopFailure", "TodoCreated", "TodoCompleted", "InstructionsLoaded", "FileChanged"}
}

func (Adapter) HookEvents() []string { return HookEvents() }

// agentHookEvents leaves out FileChanged: Qwen registers watch paths only
// for hooks without an agent scope, so an agent's FileChanged hook never runs.
func agentHookEvents() []string {
	return slices.DeleteFunc(HookEvents(), func(event string) bool { return event == "FileChanged" })
}
