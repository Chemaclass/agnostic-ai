package gemini

import (
	"fmt"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{
	ProjectRootVariable: "GEMINI_PROJECT_DIR",
	CommandForm:         emit.HookCommandForm{HandlerListKey: "hooks"},
}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

func (Adapter) HookEvents() []string {
	return []string{
		"BeforeTool", "AfterTool", "BeforeAgent", "AfterAgent", "Notification",
		"SessionStart", "SessionEnd", "PreCompress", "BeforeModel", "AfterModel", "BeforeToolSelection",
	}
}

// Gemini discards definitions without a nested hooks array. Keep a command
// list together so sequential execution applies to the whole group.
func buildHooks(sess *emit.Session, hooks []spec.Entry) map[string]any {
	byEvent := map[string][]map[string]any{}
	for _, h := range hooks {
		meta := emit.ResolveMeta(h.Meta, target)
		event, _ := meta["event"].(string)
		handlers := hookHandlersWithSession(sess, h)
		if event == "" || len(handlers) == 0 {
			continue
		}
		for _, handler := range handlers {
			// The hook runner spreads a handler's env over the process
			// env, under bash and PowerShell alike (hookRunner.ts).
			env, _ := handler["env"].(map[string]any)
			handler["env"] = emit.WithHookTarget(env, any(target))
		}
		definition := map[string]any{"hooks": handlers}
		if matcher, _ := meta["matcher"].(string); matcher != "" {
			definition["matcher"] = matcher
			if event == "SessionStart" && matcher == "compact" {
				sess.Notes().Project(fmt.Sprintf("gemini: hook %q uses a SessionStart matcher of compact, which Gemini does not fire. Use PreCompress to run before compaction.", h.Name))
			}
		}
		if sequential, ok := meta["sequential"].(bool); ok {
			definition["sequential"] = sequential
		}
		byEvent[event] = append(byEvent[event], definition)
	}
	out := map[string]any{}
	for event, definitions := range byEvent {
		out[event] = definitions
	}
	return out
}

func hookHandlers(h spec.Entry) []map[string]any {
	return hookHandlersWithSession(nil, h)
}

func hookHandlersWithSession(sess *emit.Session, h spec.Entry) []map[string]any {
	native, _ := h.Meta["x-gemini"].(map[string]any)
	if raw, exists := native["hooks"]; exists {
		return nativeHookHandlers(sess, h, raw)
	}
	meta := emit.ResolveMeta(h.Meta, target)
	var handlers []map[string]any
	for _, command := range emit.HookCommands(meta["command"]) {
		// No args field: the args fold into the command, quoted for bash,
		// which PowerShell on Windows also reads for args without `'`.
		handler := map[string]any{"type": "command", "command": emit.WrapPortableHook(h, target, sess.ShellHookCommand(command, target, meta))}
		if description, _ := meta["description"].(string); description != "" {
			handler["description"] = description
		}
		// A spec's filename-safe name is distinct from Gemini's display name.
		if name, _ := native["name"].(string); name != "" {
			handler["name"] = name
		}
		if env, ok := native["env"].(map[string]any); ok {
			handler["env"] = env
		}
		if timeout, ok := HookTimeout(h.Meta); ok {
			handler["timeout"] = timeout
		}
		handlers = append(handlers, handler)
	}
	return handlers
}

func nativeHookHandlers(sess *emit.Session, h spec.Entry, raw any) []map[string]any {
	var handlers []map[string]any
	for _, meta := range emit.HookCommandEntries(raw) {
		handler := map[string]any{"type": "command", "command": emit.WrapPortableHook(h, target, sess.RewriteHookPath(meta["command"].(string), target, meta))}
		for _, key := range []string{"name", "description", "timeout", "env"} {
			if value, exists := meta[key]; exists {
				handler[key] = value
			}
		}
		handlers = append(handlers, handler)
	}
	return handlers
}

// HookTimeout returns a hook's timeout in Gemini's milliseconds: the
// spec's seconds times 1000, or `x-gemini.timeout` as written, since
// namespaced fields use native units, including subsecond imports.
func HookTimeout(meta map[string]any) (any, bool) {
	native, _ := meta["x-gemini"].(map[string]any)
	if timeout, exists := native["timeout"]; exists {
		return timeout, true
	}
	if timeout, ok := emit.IntField(meta, "timeout"); ok {
		return timeout * 1000, true
	}
	return nil, false
}
