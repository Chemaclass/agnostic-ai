package trae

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
			spec.KindRule:    {".trae/rules/r1.md", ".trae/rules/r2.md", ".trae/rules/r3.md"},
			spec.KindAgent:   {".trae/agents/alpha.md", ".trae/agents/beta.md", ".trae/agents/gamma.md"},
			spec.KindSkill:   {".trae/skills/uno/SKILL.md", ".trae/skills/dos/SKILL.md", ".trae/skills/tres/SKILL.md"},
			spec.KindCommand: {".trae/commands/cmd-one.md", ".trae/commands/cmd-two.md", ".trae/commands/cmd-three.md"},
			spec.KindMCP:     {".trae/mcp.json"},
			spec.KindHook:    {".trae/hooks.json"},
			spec.KindIgnore:  {".trae/.ignore"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the trae
// adapter declares in caps.Supports (Agent, Skill, Rule, Command, MCP,
// Hook, Ignore) with three specimens per kind (two for MCP, covering
// stdio and http; two for hooks, covering a matcher group and a
// matcher-less event; one ignore).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Meta: map[string]any{"tools": []any{}}, Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Meta: map[string]any{"tools": []any{"Read"}, "x-trae": map[string]any{"tools": ""}}, Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindCommand, Name: "cmd-one", Path: "commands/cmd-one.md", Body: "cmd one body"},
		{Kind: spec.KindCommand, Name: "cmd-two", Path: "commands/cmd-two.md", Body: "cmd two body"},
		{Kind: spec.KindCommand, Name: "cmd-three", Path: "commands/cmd-three.md", Body: "cmd three body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"env":     map[string]any{"ROOT": "/tmp"},
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type":    "http",
				"url":     "https://example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer token"},
			},
		},
		{
			Kind: spec.KindHook, Name: "fmt-go",
			Meta: map[string]any{"event": "PostToolUse", "matcher": "Edit|Write", "command": "gofmt -w", "timeout": 10},
		},
		{
			Kind: spec.KindHook, Name: "session-start",
			Meta: map[string]any{"event": "SessionStart", "command": "echo session"},
		},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
	}
	return spec.NewBundle(entries)
}
