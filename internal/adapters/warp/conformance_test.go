package warp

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
				"warp": {
					RulesFile:    "AGENTS-rules.md",
					WorkflowsDir: ".warp/workflows",
				},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindAgent: {".warp/workflows/alpha.yaml", ".warp/workflows/beta.yaml", ".warp/workflows/gamma.yaml"},
			spec.KindSkill: {".agents/skills/uno/SKILL.md"},
			spec.KindRule:  {"AGENTS-rules.md"},
			spec.KindMCP:   {".warp/.mcp.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body",
			Meta: map[string]any{"x-warp": map[string]any{"shells": []any{"zsh"}, "author": "release-eng"}},
		},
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
				"cwd":     "/workspace",
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp"},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
		// Absent from the golden tree on purpose: no `command` means
		// nothing for Warp to launch, so the entry is declined (#753).
		{
			Kind: spec.KindMCP, Name: "partial-stdio",
			Meta: map[string]any{"type": "stdio", "args": []any{"--flag"}},
		},
	}
	return spec.NewBundle(entries)
}
