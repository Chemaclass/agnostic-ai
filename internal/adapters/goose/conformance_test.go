package goose

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		Config: &config.Config{
			Outputs: map[string]config.Output{"goose": {RulesFile: ".goosehints", MCPFile: ".agents/plugins/agnostic-ai/.mcp.json"}},
		},
		NoWarningsConfig: &config.Config{Outputs: map[string]config.Output{"goose": {MCPFile: ".agents/plugins/agnostic-ai/.mcp.json"}}},
		HeaderConfig: &config.Config{
			Outputs: map[string]config.Output{"goose": {RulesFile: ".goosehints"}},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindAgent: {".agents/agents/alpha.md", ".agents/agents/beta.md", ".agents/agents/gamma.md"},
			spec.KindHook:  {".agents/plugins/agnostic-ai/hooks/hooks.json", ".agents/plugins/agnostic-ai/plugin.json"},
			spec.KindRule:  {".goosehints"},
			spec.KindSkill: {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindMCP:   {".agents/plugins/agnostic-ai/.mcp.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// Goose declares MCP but writes it only with outputs.goose.mcp-file
// set; without it an MCP entry warns like an undeclared kind.
func TestEmit_MCPWithoutAnMCPFileWarns(t *testing.T) {
	testutil.TempCwd(t)
	emit.ResetCapabilityWarnings()
	t.Cleanup(emit.ResetCapabilityWarnings)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "stdio-server", Meta: map[string]any{"command": "npx"}},
		{Kind: spec.KindReview, Name: "review", Body: "Check the change."},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{OnUnsupported: "warn"}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	if got := emit.PendingCapabilityWarningsCount(); got != 2 {
		t.Errorf("expected 2 capability warnings (mcp and review), got %d", got)
	}
}

// kitSinkBundle returns a Bundle exercising every kind the goose
// adapter declares in caps.Supports. The agent and skill entries
// use the same names, paths, and bodies as every other adapter's
// kit-sink skills so the shared `.agents/skills/` tree stays
// byte-identical.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindHook, Name: "fmt-go", Meta: map[string]any{"event": "PostToolUse", "matcher": "developer__shell", "command": "gofmt -w", "timeout": 10}},
		{Kind: spec.KindMCP, Name: "docs", Meta: map[string]any{"command": "docs-mcp", "args": []any{"--offline"}, "cwd": "${PLUGIN_ROOT}"}},
	}
	return spec.NewBundle(entries)
}
