package opencode

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		Config: &config.Config{
			Outputs: map[string]config.Output{
				"opencode": {
					RulesFile:            "AGENTS-rules.md",
					EmitSkillsAsCommands: true,
				},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindAgent:    {".opencode/agents/alpha.md", ".opencode/agents/beta.md", ".opencode/agents/gamma.md"},
			spec.KindCommand:  {".opencode/commands/deploy.md"},
			spec.KindSkill:    {".opencode/skills/uno/SKILL.md", ".opencode/skills/dos/SKILL.md", ".opencode/skills/tres/SKILL.md"},
			spec.KindRule:     {"AGENTS-rules.md"},
			spec.KindHook:     {".opencode/plugins/fmt-go.ts", ".opencode/plugins/notify-idle.ts", ".opencode/plugins/guard-shell-v2.ts"},
			spec.KindMCP:      {"opencode.json"},
			spec.KindSettings: {"opencode.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the opencode
// adapter declares in caps.Supports. "disabled-server" actually sets
// `disabled: true` (#555: the fixture was named for a server that
// never carried the flag, so the kit sink emitted with no disable
// state at all; this fixture now exercises the path its name
// promises).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{
			"model": "example/model",
			"x-opencode": map[string]any{"permissions": []any{
				map[string]any{"action": "read", "resource": "secrets/*", "effect": "deny"},
			}},
		}},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body",
			Meta: map[string]any{"tools": []any{"Read"}, "permission": map[string]any{
				"read": map[string]any{"secrets/public/*": "allow", "secrets/*": "deny"},
				"bash": "ask",
			}},
			NestedKeys: map[string][]string{
				"permission":         {"read", "bash"},
				"permission\x00read": {"secrets/public/*", "secrets/*"},
			},
		},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body", Meta: map[string]any{
			"tools": []any{"Read"}, "x-opencode": map[string]any{"disabled": false},
		}},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindCommand, Name: "deploy", Path: "commands/deploy.md", Meta: map[string]any{"description": "Ship the build"}, Body: "deploy command body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Meta: map[string]any{"disable-model-invocation": true}, Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		// Both plugin shapes: a tool hook keyed directly on the returned
		// object, and a bus event routed through the single `event` hook.
		{
			Kind: spec.KindHook, Name: "fmt-go", Path: "hooks/fmt-go.yaml",
			Meta: map[string]any{"event": "PostToolUse", "matcher": "edit", "command": "gofmt -w ."},
		},
		{
			Kind: spec.KindHook, Name: "notify-idle", Path: "hooks/notify-idle.yaml",
			Meta: map[string]any{"event": "session.idle", "command": "echo done"},
		},
		{
			Kind: spec.KindHook, Name: "guard-shell-v2", Path: "hooks/guard-shell-v2.yaml",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "shell", "command": "echo guard", "x-opencode": map[string]any{"plugin-api": "v2"}},
		},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"cwd": "/srv/project",
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "timeout": 5000},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
	}
	return spec.NewBundle(entries)
}
