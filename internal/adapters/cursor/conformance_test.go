package cursor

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
				"cursor": {CommandsDir: ".cursor/commands"},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:        {".cursor/rules/r1.mdc", ".cursor/rules/r2.mdc", ".cursor/rules/r3.mdc"},
			spec.KindAgent:       {".cursor/agents/alpha.md", ".cursor/agents/beta.md", ".cursor/agents/gamma.md"},
			spec.KindCommand:     {".cursor/commands/deploy.md"},
			spec.KindSkill:       {".cursor/skills/uno/SKILL.md", ".cursor/skills/dos/SKILL.md", ".cursor/skills/tres/SKILL.md"},
			spec.KindHook:        {".cursor/hooks.json"},
			spec.KindMCP:         {".cursor/mcp.json"},
			spec.KindReview:      {"BUGBOT.md", "backend/BUGBOT.md"},
			spec.KindEnvironment: {".cursor/environment.json"},
			spec.KindIgnore:      {".cursorignore"},
			spec.KindSettings:    {".cursor/cli.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindCommand, Name: "deploy", Path: "commands/deploy.md", Meta: map[string]any{"description": "Ship the build"}, Body: "deploy command body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindHook, Name: "audit-shell",
			Meta: map[string]any{"event": "beforeShellExecution", "matcher": "rm|dd", "command": "echo audit"},
		},
		{
			Kind: spec.KindHook, Name: "fmt-edit",
			Meta: map[string]any{"event": "afterFileEdit", "command": "echo fmt"},
		},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"envFile": "${workspaceFolder}/.env",
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"auth": map[string]any{"CLIENT_ID": "abc123", "scopes": []any{"read"}},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x"},
		},
		{Kind: spec.KindReview, Name: "bugbot", Path: "reviews/bugbot.md", Body: "review root guidance"},
		{Kind: spec.KindReview, Name: "be", Path: "reviews/backend/be.md", Scope: "backend", Body: "review backend guidance"},
		{
			Kind: spec.KindEnvironment, Name: "default", Path: "environments/default.yaml",
			Meta: map[string]any{
				"name": "default", "install": "go mod download",
				"variables":       []any{map[string]any{"name": "PACKAGE_TOKEN", "secret": true}},
				"allowed-domains": []any{"registry.example.com"},
			},
		},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
		{
			Kind: spec.KindSettings, Name: "protected", Path: "settings/protected.yaml",
			Meta: map[string]any{"protected": map[string]any{"paths": []any{"composer.lock"}, "decision": "deny"}},
		},
	}
	return spec.NewBundle(entries)
}
