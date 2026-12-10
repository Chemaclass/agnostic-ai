package windsurf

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
				"windsurf": {WorkflowsDir: ".windsurf/workflows"},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:     {".devin/rules/r1.md", ".devin/rules/r2.md", ".devin/rules/r3.md", "backend/.devin/rules/r4.md"},
			spec.KindAgent:    {".devin/agents/alpha.md", ".devin/agents/beta.md", ".devin/agents/gamma.md", ".devin/agents/delta.md"},
			spec.KindSkill:    {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindIgnore:   {".devinignore", ".windsurfignore"},
			spec.KindMCP:      {".devin/mcp_config.json"},
			spec.KindHook:     {".devin/hooks.v1.json"},
			spec.KindSettings: {".devin/config.json"},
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
			Kind: spec.KindRule, Name: "r4", Path: "rules/backend/r4.md",
			Scope: "backend", Body: "scoped rule body",
		},
		{
			Kind: spec.KindRule, Name: "r5", Path: "rules/r5.md", Body: "glob rule body",
			Meta: map[string]any{
				"description": "Test file conventions",
				"globs":       "**/*.test.ts",
				"alwaysApply": false,
			},
		},
		{
			Kind: spec.KindRule, Name: "r6", Path: "rules/r6.md", Body: "model decision rule body",
			Meta: map[string]any{"description": "Applies to API design", "alwaysApply": false},
		},
		{
			Kind: spec.KindRule, Name: "r7", Path: "rules/backend/r7.md", Scope: "backend", Body: "native glob rule body",
			Meta: map[string]any{"alwaysApply": false, "x-windsurf": map[string]any{"globs": []string{"*.go"}}},
		},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{
			Kind: spec.KindAgent, Name: "delta", Path: "agents/backend/delta.md",
			Scope: "backend", Body: "delta body",
		},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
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
			Meta: map[string]any{"event": "PostToolUse", "matcher": "edit", "command": "gofmt -w"},
		},
		{
			Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml",
			Meta: map[string]any{"permissions": map[string]any{
				"allow": []any{"Read(**)", "Bash(go test:*)"},
				"deny":  []any{"Bash(rm:*)"},
				"ask":   []any{"Write(.env*)"},
			}},
		},
	}
	return spec.NewBundle(entries)
}
