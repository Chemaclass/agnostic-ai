package continueai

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
				"continue": {AssistantsDir: ".continue/assistants"},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:  {".continue/rules/r1.md", ".continue/rules/r2.md", ".continue/rules/r3.md"},
			spec.KindAgent: {".continue/rules/agent-alpha.md", ".continue/rules/agent-beta.md", ".continue/rules/agent-gamma.md"},
			spec.KindSkill: {".continue/skills/uno/SKILL.md", ".continue/skills/dos/SKILL.md", ".continue/skills/tres/SKILL.md"},
			spec.KindMCP:   {".continue/mcpServers/stdio-server.yaml", ".continue/mcpServers/http-server.yaml", ".continue/mcpServers/disabled-server.yaml"},
		},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the continue
// adapter declares in caps.Supports (Agent, Skill, Rule, MCP) with
// three specimens per kind. MCPs span stdio-with-env +
// http-with-headers-and-env + disabled-with-command. The ws entry and
// the url-less one are absent from the golden tree by design: that
// absence is the guard against re-emitting a server shape Continue
// throws on. So is the missing `env` on the http server, which belongs
// to the stdio branch alone.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindRule, Name: "r4", Path: "rules/r4.md", Body: "glob rule body",
			Meta: map[string]any{
				"description": "TypeScript conventions",
				"globs":       "**/*.ts",
				"alwaysApply": false,
			},
		},
		{
			Kind: spec.KindRule, Name: "r5", Path: "rules/backend/r5.md",
			Scope: "backend", Body: "scoped rule body",
		},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"env":     map[string]any{"ALLOWED_PATHS": ".", "GITHUB_TOKEN": "${GITHUB_TOKEN}"},
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type":    "http",
				"url":     "https://example.test/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${API_KEY}"},
				"env":     map[string]any{"TOKEN": "abc"},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x"},
		},
		{
			Kind: spec.KindMCP, Name: "ws-server",
			Meta: map[string]any{"type": "ws", "url": "wss://example.test/ws"},
		},
		{
			Kind: spec.KindMCP, Name: "urlless-server",
			Meta: map[string]any{"type": "http"},
		},
	}
	return spec.NewBundle(entries)
}
