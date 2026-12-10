package grok

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{ScriptsDir: ".grok/hook-scripts", ProjectRootVariable: "CLAUDE_PROJECT_DIR"}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

// HookEvents includes the documented events and the historical StopCancelled,
// which the page omits but Grok 1.0.4 added ("New StopCancelled hook
// event", xai-grok-shell changelogs/1.0.4.md) and xai-grok-hooks
// src/event.rs declares.
func HookEvents() []string {
	return []string{"SessionStart", "SessionEnd", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied", "Stop", "StopFailure", "StopCancelled", "Notification", "SubagentStart", "SubagentStop", "PreCompact", "PostCompact"}
}

func (Adapter) HookEvents() []string { return HookEvents() }

// failClosedEvents are the two events where Grok denies the action when a
// `failClosed: true` hook fails; elsewhere it is ignored and logged.
var failClosedEvents = []string{"PreToolUse", "UserPromptSubmit"}

func HookFile(e spec.Entry, scriptDirs ...string) ([]byte, error) {
	return HookFileInto(emit.DiscardNotes, e, scriptDirs...)
}

func HookFileInto(notes *emit.Notes, e spec.Entry, scriptDirs ...string) ([]byte, error) {
	return hookFileWithSession(nil, notes, e, scriptDirs...)
}

func hookFileWithSession(sess *emit.Session, notes *emit.Notes, e spec.Entry, scriptDirs ...string) ([]byte, error) {
	scriptDir := emit.HookScriptsDir(target)
	if len(scriptDirs) > 0 {
		scriptDir = scriptDirs[0]
	}
	if err := spec.ValidateName(spec.KindHook, e.Name); err != nil {
		return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
	}
	meta := emit.ResolveMeta(e.Meta, target)
	if native, ok := meta["hooks"].(map[string]any); ok {
		return nativeHookFile(e, native, scriptDir)
	}

	event, _ := meta["event"].(string)
	if event == "" {
		return nil, nil
	}
	if !slices.Contains(HookEvents(), event) {
		return nil, fmt.Errorf("grok hook %s: unsupported event %q", e.Name, event)
	}
	if kind, _ := meta["type"].(string); kind != "" && kind != "command" {
		return nil, fmt.Errorf("grok hook %s: only native command hooks are supported", e.Name)
	}
	for _, key := range []string{"commandWindows", "shell"} {
		if meta[key] != nil {
			return nil, fmt.Errorf("grok hook %s: %s has no verified native field; use a native platform script", e.Name, key)
		}
	}
	var handlers []any
	for _, command := range emit.HookCommands(meta["command"]) {
		args := emit.HookArgs(target, meta)
		if runtime.GOOS == "windows" && !emit.PowerShellReadsFold(command, args) {
			return nil, fmt.Errorf("grok hook %s: args cannot be preserved in Windows PowerShell; use a native wrapper script", e.Name)
		}
		rewritten := emit.RewriteGrokHookPath(command, scriptDir, len(args) > 0)
		rewritten = sess.RewriteHookPath(rewritten, target, meta)
		if runtime.GOOS == "windows" {
			if err := ValidateWindowsScriptRewrite(command, rewritten, scriptDir); err != nil {
				return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
			}
			if !emit.PowerShellReadsFold(rewritten, args) {
				return nil, fmt.Errorf("grok hook %s: rewritten script args require a native wrapper on Windows", e.Name)
			}
		}
		handler := map[string]any{"type": "command", "command": emit.ExecFormCommand(rewritten, args), "env": emit.WithHookTarget(emit.StringMap(meta["env"]), target)}
		if timeout, ok := meta["timeout"]; ok {
			handler["timeout"] = timeout
		}
		if emit.HookBoolMeta(meta, "failClosed") && slices.Contains(failClosedEvents, event) {
			handler["failClosed"] = true
		}
		handlers = append(handlers, handler)
	}
	if len(handlers) == 0 {
		return nil, nil
	}
	if emit.HookBoolMeta(meta, "failClosed") && !slices.Contains(failClosedEvents, event) {
		notes.FieldNoOp(target, spec.KindHook, "failClosed", 1, "Grok applies failClosed to PreToolUse and UserPromptSubmit only, and ignores it on "+event)
	}
	group := map[string]any{"hooks": handlers}
	if matcher, ok := meta["matcher"]; ok {
		if event == "Stop" || event == "UserPromptSubmit" {
			notes.FieldNoOp(target, spec.KindHook, "matcher", 1, "Grok ignores matchers for "+event)
		} else {
			group["matcher"] = matcher
		}
	}
	data, err := json.MarshalIndent(map[string]any{"hooks": map[string]any{event: []any{group}}}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
	}
	return append(data, '\n'), nil
}

// nativeHookFile renders a hook whose x-grok block carries Grok's own hooks
// object: a copy of it with each command pointed at scriptDir.
func nativeHookFile(e spec.Entry, native map[string]any, scriptDir string) ([]byte, error) {
	encoded, err := json.Marshal(native)
	if err != nil {
		return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
	}
	var cloned map[string]any
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
	}
	native = cloned
	for event, raw := range native {
		if !slices.Contains(HookEvents(), event) {
			return nil, fmt.Errorf("grok hook %s: unsupported event %q", e.Name, event)
		}
		groups, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("grok hook %s: invalid groups for %s", e.Name, event)
		}
		for _, rawGroup := range groups {
			group, ok := rawGroup.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("grok hook %s: invalid group", e.Name)
			}
			handlers, ok := group["hooks"].([]any)
			if !ok {
				return nil, fmt.Errorf("grok hook %s: invalid handlers", e.Name)
			}
			for _, rawHandler := range handlers {
				handler, ok := rawHandler.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("grok hook %s: invalid handler", e.Name)
				}
				kind, _ := handler["type"].(string)
				switch kind {
				case "http":
					address, _ := handler["url"].(string)
					if preview.URLCredentialIn(preview.DetectorText(address)) {
						return nil, fmt.Errorf("grok hook %s: HTTP handler URL contains a literal credential", e.Name)
					}
					parsed, err := url.Parse(address)
					if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
						return nil, fmt.Errorf("grok hook %s: HTTP handler requires an HTTP or HTTPS url", e.Name)
					}
					continue
				case "command":
				default:
					return nil, fmt.Errorf("grok hook %s: unsupported native handler type", e.Name)
				}
				if command, ok := handler["command"].(string); ok {
					var rewritten string
					if filepath.IsAbs(scriptDir) {
						rewritten = emit.RewriteUserHookPath(command, target, scriptDir)
					} else {
						rewritten = emit.RewriteGrokHookPath(command, scriptDir)
					}
					if runtime.GOOS == "windows" {
						if err := ValidateWindowsScriptRewrite(command, rewritten, scriptDir); err != nil {
							return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
						}
					}
					handler["command"] = rewritten
				}
			}
		}
	}
	data, err := json.MarshalIndent(map[string]any{"hooks": native}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("grok hook %s: %w", e.Name, err)
	}
	return append(data, '\n'), nil
}

func ValidateWindowsScriptRewrite(before, after, scriptDir string) error {
	if before != after && strings.Contains(after, emit.ShellQuote(strings.TrimRight(scriptDir, "/"))+"/") {
		return errors.New("shared script path requires shell-specific quoting; use a native wrapper command on Windows")
	}
	return nil
}
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	dir := emit.OutputHooksDir(cfg, target, emit.OutputSubDir(cfg, target, "hooks", ".grok/hooks"))
	if err := sess.MaterializeNeutralHookScripts(scriptHooks(hooks), target, emit.OutputSubDir(cfg, target, "hook-scripts", ".grok/hook-scripts"), dryRun); err != nil {
		return err
	}
	for _, e := range hooks {
		data, err := hookFileWithSession(sess, sess.Notes(), e, emit.OutputSubDir(cfg, target, "hook-scripts", ".grok/hook-scripts"))
		if err != nil {
			return err
		}
		if len(data) == 0 {
			continue
		}
		if err := sess.WriteFile(filepath.Join(dir, e.Name+".json"), string(data), dryRun); err != nil {
			return err
		}
	}
	return nil
}

func NativeHookCommands(e spec.Entry) []string {
	meta := emit.ResolveMeta(e.Meta, target)
	commands := emit.HookCommands(meta["command"])
	if native, ok := meta["hooks"].(map[string]any); ok {
		for _, raw := range native {
			groups, _ := raw.([]any)
			for _, rawGroup := range groups {
				group, _ := rawGroup.(map[string]any)
				handlers, _ := group["hooks"].([]any)
				for _, rawHandler := range handlers {
					handler, _ := rawHandler.(map[string]any)
					if command, ok := handler["command"].(string); ok {
						commands = append(commands, command)
					}
				}
			}
		}
	}
	return commands
}
func scriptHooks(hooks []spec.Entry) []spec.Entry {
	var out []spec.Entry
	for _, hook := range hooks {
		copy := hook
		copy.Meta = maps.Clone(hook.Meta)
		copy.Meta["command"] = NativeHookCommands(hook)
		out = append(out, copy)
	}
	return out
}
