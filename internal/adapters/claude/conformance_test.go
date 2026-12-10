package claude

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindAgent:       {".claude/agents/alpha.md", ".claude/agents/beta.md", ".claude/agents/gamma.md"},
			spec.KindSkill:       {".claude/skills/uno/SKILL.md", ".claude/skills/dos/SKILL.md", ".claude/skills/tres/SKILL.md"},
			spec.KindRule:        {".claude/rules/r1.md", ".claude/rules/r2.md", ".claude/rules/r3.md"},
			spec.KindHook:        {".claude/settings.json"},
			spec.KindMCP:         {".mcp.json"},
			spec.KindCommand:     {".claude/commands/cmd-one.md", ".claude/commands/cmd-two.md", ".claude/commands/cmd-three.md"},
			spec.KindSettings:    {".claude/settings.json"},
			spec.KindEnvironment: {".claude/launch.json"},
		},
		HeaderlessSuffixes: []string{".json", ".sh"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the claude
// adapter declares in caps.Supports with three specimens per kind.
// Hooks span multiple lifecycle events, MCPs cover stdio + http +
// disabled-with-command.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body", Meta: map[string]any{"readonly": true}},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		// delta pins the per-target `effort` map in emitted bytes: this
		// adapter names itself in it, so the golden must show the picked
		// scalar rather than the nested mapping the map form used to
		// leak here (#968).
		{
			Kind: spec.KindAgent, Name: "delta", Path: "agents/delta.md", Body: "delta body",
			Meta: map[string]any{"effort": map[string]any{"claude": "xhigh", "qoder": 8000, "factory": "high"}},
		},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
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
			Kind: spec.KindEnvironment, Name: "dev", Path: "environments/dev.yaml",
			Meta: map[string]any{"install": "npm ci", "dev-commands": []any{
				map[string]any{"name": "web", "command": "npm run dev", "port": 3000},
			}},
		},
		{Kind: spec.KindCommand, Name: "cmd-one", Path: "commands/cmd-one.md", Body: "cmd one body"},
		{Kind: spec.KindCommand, Name: "cmd-two", Path: "commands/cmd-two.md", Body: "cmd two body"},
		{Kind: spec.KindCommand, Name: "cmd-three", Path: "commands/cmd-three.md", Body: "cmd three body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"timeout": 600000, "alwaysLoad": true, "bareElicitationCapability": false,
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"alwaysLoad": false, "bareElicitationCapability": true,
				"headersHelper": "/opt/bin/get-mcp-auth-headers.sh",
				"oauth": map[string]any{
					"clientId":              "client-abc",
					"callbackPort":          8080,
					"authServerMetadataUrl": "https://auth.example.test/.well-known/openid-configuration",
					"scopes":                "channels:read chat:write",
				},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
		{
			Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml",
			Meta: map[string]any{
				"model":       "claude-opus-4-8",
				"permissions": map[string]any{"allow": []any{"Bash(go test:*)"}, "deny": []any{"Bash(rm:*)"}},
			},
		},
	}
	return spec.NewBundle(entries)
}
