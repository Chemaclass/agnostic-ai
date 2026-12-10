package amp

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
				"amp": {RulesFile: "AGENTS-rules.md"},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindSkill:       {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindRule:        {"AGENTS-rules.md"},
			spec.KindEnvironment: {".agents/setup", ".amp/services.yaml"},
		},
		// Amp has no agent file, so agent bodies land in the rules
		// document. MCP and settings share .amp/settings.json, so each is
		// proven by the key it writes there, not by the path.
		ExpectedText: map[spec.Kind]adaptertest.FileText{
			spec.KindAgent:    {Path: "AGENTS-rules.md", AnyOf: []string{"<!-- source: agents/alpha.md -->", "<!-- source: agents/beta.md -->", "<!-- source: agents/gamma.md -->"}},
			spec.KindMCP:      {Path: ".amp/settings.json", AnyOf: []string{ampMCPKey}},
			spec.KindSettings: {Path: ".amp/settings.json", AnyOf: []string{toolsDisableKey}},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle that exercises every kind the amp
// adapter declares in caps.Supports with three specimens per kind.
// MCPs span stdio + http + disabled-with-command so transport
// branches in buildMCPEntry are all exercised. The settings spec
// carries both an `x-amp` block, which lands, and a portable
// permission list, which only raises a coverage note.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"transport": "sse",
				"oauth":     map[string]any{"clientId": "audit-client", "authUrl": "https://audit.invalid/auth", "tokenUrl": "https://audit.invalid/token"},
				"x-amp":     map[string]any{"includeTools": []any{"list_issues", "create_issue"}},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x"},
		},
		{
			Kind: spec.KindSettings, Name: "policy", Path: "settings/policy.yaml",
			Meta: map[string]any{
				"permissions": map[string]any{"deny": []any{"Bash(rm:*)"}},
				"x-amp":       map[string]any{"amp.tools.disable": []any{"builtin:oracle"}},
			},
		},
		{
			Kind: spec.KindEnvironment, Name: "development",
			Meta: map[string]any{
				"install":   "go mod download",
				"terminals": []any{map[string]any{"name": "dev", "command": "go run ."}},
			},
		},
	}
	return spec.NewBundle(entries)
}
