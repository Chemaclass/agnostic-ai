package antigravity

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
				"antigravity": {RulesFile: ".agent/AGENTS-rules.md"},
			},
		},
		NoWarningsConfig: &config.Config{},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:  {".agents/rules/r1.md", ".agents/rules/r2.md", ".agents/rules/r3.md"},
			spec.KindAgent: {".agents/agents/alpha/agent.md", ".agents/agents/beta/agent.md", ".agents/agents/gamma/agent.md"},
			spec.KindSkill: {".agents/skills/s1/SKILL.md", ".agents/skills/s2/SKILL.md", ".agents/skills/s3/SKILL.md"},
			spec.KindMCP:   {".agents/mcp_config.json"},
			spec.KindHook:  {".agents/hooks.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle that exercises every kind the
// antigravity adapter declares in caps.Supports with three specimens
// per kind (two for MCP, covering stdio and remote). Hook/Command
// entries are intentionally absent so the capability-parity test can
// assert the warning channel.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindRule, Name: "r4", Path: "rules/backend/r4.md",
			Scope: "backend", Body: "scoped rule body",
		},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body", Meta: map[string]any{"model": "flash_lite"}},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "s1", Path: "skills/s1/SKILL.md", Meta: map[string]any{"description": "skill 1"}, Body: "skill 1 body"},
		{Kind: spec.KindSkill, Name: "s2", Path: "skills/s2/SKILL.md", Meta: map[string]any{"description": "skill 2"}, Body: "skill 2 body"},
		{Kind: spec.KindSkill, Name: "s3", Path: "skills/s3/SKILL.md", Meta: map[string]any{"description": "skill 3"}, Body: "skill 3 body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"env":     map[string]any{"ROOT": "/tmp"},
				"cwd":     "/workspace",
			},
		},
		{
			Kind: spec.KindHook, Name: "fmt-go",
			Meta: map[string]any{
				"event":   "PostToolUse",
				"matcher": "edit_file",
				"command": "gofmt -w",
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type":     "http",
				"url":      "https://example.test/mcp",
				"headers":  map[string]any{"Authorization": "Bearer token"},
				"disabled": true,
			},
		},
	}
	return spec.NewBundle(entries)
}
