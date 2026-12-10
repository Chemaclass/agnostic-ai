package copilot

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
		HeaderConfig: &config.Config{
			Outputs: map[string]config.Output{
				"copilot": {
					RulesFile:    ".github/copilot-instructions.md",
					ChatmodesDir: ".github/chatmodes",
				},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:        {".github/instructions/r1.instructions.md", ".github/instructions/r2.instructions.md", ".github/instructions/r3.instructions.md"},
			spec.KindAgent:       {".github/agents/alpha.agent.md", ".github/agents/beta.agent.md", ".github/agents/gamma.agent.md"},
			spec.KindSkill:       {".github/skills/uno/SKILL.md", ".github/skills/dos/SKILL.md", ".github/skills/tres/SKILL.md"},
			spec.KindMCP:         {".vscode/mcp.json"},
			spec.KindHook:        {".github/hooks/agnostic-ai.json"},
			spec.KindSettings:    {".github/copilot/settings.json"},
			spec.KindEnvironment: {NativeSetupStepsPath},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the copilot
// adapter declares in caps.Supports (Agent, Skill, Rule, MCP, Hook)
// with three specimens per kind. MCPs cover stdio + http + disabled-
// with-command, plus VS Code's cwd/envFile/dev/sandboxEnabled/sandbox
// (stdio) and oauth (http) extras (#692). The one hook specimen sets `event:
// PreToolUse` and `matcher: Bash`, this repo's dominant PascalCase
// vocabulary: Copilot's own "VS Code compatible" payload format
// applies Claude's matcher semantics to that spelling, so the matcher
// reaches it unchanged with no coverage note, unlike a camelCase
// `preToolUse` event paired with the same matcher (#629).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{
			Kind: spec.KindEnvironment, Name: "dev", Path: "environments/dev.yaml",
			Meta: map[string]any{"install": "npm ci", "x-copilot": map[string]any{"setup-steps": true}},
		},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body", Meta: map[string]any{"globs": "**/*.go"}},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body", Meta: map[string]any{"globs": "**/*.ts"}},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body", Meta: map[string]any{"globs": "**/*.py"}},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Meta: map[string]any{"allowed-tools": []any{"Read", "Bash", "Bash(git diff *)"}}, Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{"model": "gpt-5.4"}},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"cwd":            "${workspaceFolder}",
				"x-copilot":      map[string]any{"timeout": 45000, "disableToolCache": true, "deferTools": "auto"},
				"envFile":        "${workspaceFolder}/.env",
				"sandboxEnabled": true,
				"sandbox":        map[string]any{"network": map[string]any{"allowedDomains": []any{"registry.npmjs.org"}}},
				"dev":            map[string]any{"watch": "src/**/*.ts", "debug": map[string]any{"type": "node"}},
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"oauth":     map[string]any{"clientId": "example-client-id"},
				"x-copilot": map[string]any{"oauthClientId": "native-client-id", "timeout": 45000, "oauthScopes": []any{"read"}, "oauthPublicClient": false, "oauthGrantType": "client_credentials", "deferTools": "never", "filterMapping": "markdown", "slowConnectionThresholdMs": 5000, "oidc": true},
			},
		},
		{
			Kind: spec.KindMCP, Name: "editor-url",
			Meta: map[string]any{"type": "http", "url": "https://${MCP_HOST}/mcp"},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x"},
		},
		{
			Kind: spec.KindHook, Name: "guard", Path: "hooks/guard.yaml",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "hooks/guard.sh", "timeout": 10},
		},
		{
			Kind: spec.KindHook, Name: "format", Path: "hooks/format.yaml",
			Meta: map[string]any{
				"event": "PostToolUse", "matcher": "Edit",
				"command": "hooks/format.sh", "args": []any{"--fix"},
			},
		},
	}
	return spec.NewBundle(entries)
}
