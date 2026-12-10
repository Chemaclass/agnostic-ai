package gemini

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
				"gemini": {
					RulesFile:            "GEMINI-rules.md",
					EmitSkillsAsCommands: true,
				},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindAgent:    {".gemini/agents/alpha.md", ".gemini/agents/beta.md", ".gemini/agents/gamma.md"},
			spec.KindCommand:  {".gemini/commands/deploy.toml"},
			spec.KindSkill:    {".gemini/commands/skill-uno.toml", ".gemini/commands/skill-dos.toml", ".gemini/commands/skill-tres.toml"},
			spec.KindRule:     {"GEMINI-rules.md"},
			spec.KindHook:     {".gemini/settings.json"},
			spec.KindMCP:      {".gemini/settings.json"},
			spec.KindIgnore:   {".geminiignore"},
			spec.KindSettings: {".gemini/settings.json"},
		},
		HeaderlessSuffixes: []string{".json", ".sh"},
	})
}

func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Meta: map[string]any{"tools": "Read, Grep"}, Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindCommand, Name: "deploy", Path: "commands/deploy.md", Meta: map[string]any{"description": "Ship the build"}, Body: "deploy command body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindHook, Name: "fmt-go",
			Meta: map[string]any{"event": "PostToolUse", "matcher": "Edit", "command": "gofmt -w"},
		},
		{
			Kind: spec.KindHook, Name: "lint-pre",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "Write", "command": "echo pre"},
		},
		{
			Kind: spec.KindHook, Name: "session-start",
			Meta: map[string]any{"event": "SessionStart", "command": "echo session"},
		},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"timeout": 5000, "trust": true,
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"description":  "Remote MCP over HTTP",
				"includeTools": []any{"read_file"}, "excludeTools": []any{"delete_file"},
				"x-gemini": map[string]any{"oauth": map[string]any{"enabled": true, "allowPrivateNetwork": true, "authorizationResponseIssParameterSupported": false}},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x"},
		},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
	}
	return spec.NewBundle(entries)
}
