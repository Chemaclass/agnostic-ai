package codebuddy

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{ProjectRootVariable: "CODEBUDDY_PROJECT_DIR"}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

type HookCommand struct {
	Command string
	Timeout int
}

func HookCommands(cfg *config.Config, h spec.Entry) []HookCommand {
	return hookCommandsWithSession(nil, cfg, h)
}

func hookCommandsWithSession(sess *emit.Session, cfg *config.Config, h spec.Entry) []HookCommand {
	m := emit.ResolveMeta(h.Meta, target)
	scripts := emit.OutputSubDir(cfg, target, "hooks", ".codebuddy/hooks")
	var out []HookCommand
	for _, command := range emit.HookCommands(m["command"]) {
		command = sess.ShellHookCommand(command, target, m)
		command = emit.WrapPortableHook(h, target, command)
		command = strings.ReplaceAll(command, emit.HookScriptsDir(target)+"/", filepath.ToSlash(scripts)+"/")
		out = append(out, HookCommand{Command: command, Timeout: emit.HookIntMeta(m, "timeout")})
	}
	return out
}

// PromptHookEvents are the events CodeBuddy runs prompt hooks on.
func PromptHookEvents() []string { return []string{"Stop", "UserPromptSubmit", "PreToolUse"} }

func projectHandler(m map[string]any) map[string]any {
	var handler map[string]any
	switch m["type"] {
	case "http":
		handler = map[string]any{"type": "http", "url": m["url"]}
		for _, key := range []string{"method", "headers", "allowedEnvVars"} {
			if value, ok := m[key]; ok {
				handler[key] = value
			}
		}
	case "prompt", "agent":
		handler = map[string]any{"type": m["type"], "prompt": m["prompt"]}
		if emit.HookBoolMeta(m, "continueOnBlock") {
			handler["continueOnBlock"] = true
		}
	default:
		return nil
	}
	if timeout := emit.HookIntMeta(m, "timeout"); timeout > 0 {
		handler["timeout"] = timeout
	}
	return handler
}

// ValidateHooks checks hooks for project settings.
func ValidateHooks(hooks []spec.Entry, notes *emit.Notes) error {
	if err := validateHooks(hooks, true); err != nil {
		return err
	}
	count := 0
	for _, h := range hooks {
		if m := emit.ResolveMeta(h.Meta, target); m["type"] == "prompt" && m["model"] != nil {
			count++
		}
	}
	notes.FieldNoOp(target, spec.KindHook, "model", count, "CodeBuddy prompt hooks have no model field")
	return nil
}

// ValidateUserHooks checks hooks for user settings, where sync writes command handlers only.
func ValidateUserHooks(hooks []spec.Entry) error {
	return validateHooks(hooks, false)
}

func validateHooks(hooks []spec.Entry, prompts bool) error {
	for _, h := range hooks {
		m := emit.ResolveMeta(h.Meta, target)
		if m["disabled"] == true {
			return fmt.Errorf("%s: codebuddy: disabled hooks have no native mapping; exclude this target", h.Path)
		}
		event, _ := m["event"].(string)
		if event != "" && !slices.Contains(HookEvents(), event) {
			return fmt.Errorf("%s: codebuddy: unsupported hook event %q", h.Path, event)
		}
		typ, _ := m["type"].(string)
		switch {
		case typ == "" || typ == "command":
		case !prompts:
			return fmt.Errorf("%s: codebuddy: user settings take only command hooks", h.Path)
		case typ == "http":
			if url, _ := m["url"].(string); url == "" {
				return fmt.Errorf("%s: codebuddy: HTTP hooks need a URL", h.Path)
			}
		case (typ == "prompt" || typ == "agent") && slices.Contains(PromptHookEvents(), event):
			if prompt, _ := m["prompt"].(string); prompt == "" {
				return fmt.Errorf("%s: codebuddy: %s hooks need a prompt", h.Path, typ)
			}
		default:
			return fmt.Errorf("%s: codebuddy: project settings take command and HTTP hooks, or prompt and agent hooks on Stop, UserPromptSubmit, and PreToolUse", h.Path)
		}
		if _, command := m["command"]; command && typ != "" && typ != "command" {
			return fmt.Errorf("%s: codebuddy: %s hooks take no command; split it into a command hook", h.Path, typ)
		}
	}
	return nil
}

func (Adapter) HooksFile(cfg *config.Config, _, _ string) string {
	return settingsFilePath(cfg)
}

func (Adapter) HookRunHandlers(cfg *config.Config, h spec.Entry, _ *emit.Notes) ([]hookrun.Handler, error) {
	var out []hookrun.Handler
	for _, c := range HookCommands(cfg, h) {
		out = append(out, hookrun.Handler{Command: c.Command, Timeout: time.Duration(c.Timeout) * time.Second})
	}
	return out, nil
}
