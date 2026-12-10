package openhands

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
			spec.KindAgent:       {".agents/agents/alpha.md", ".agents/agents/beta.md", ".agents/agents/gamma.md"},
			spec.KindRule:        {".agents/skills/r4.md"},
			spec.KindSkill:       {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindEnvironment: {".openhands/setup.sh"},
			spec.KindHook:        {".openhands/hooks.json"},
		},
		// MCP has no project file: it reaches only an agent's mcp_servers,
		// and mcp_legacy_test.go covers the note project sync prints.
		UnwrittenKinds:     []spec.Kind{spec.KindMCP},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the openhands
// adapter emits directly: three agents and three skills, with names,
// paths, and bodies
// matching crush's and codex's kit-sink fixtures so their SKILL.md
// renders stay byte-identical (see skill_render_parity_test.go), three
// MCP specimens (stdio, sse, and http) that write no project file, and
// one environment spec covering `.openhands/setup.sh`.
// Rules cover both paths KindRule can take: r1-r3 are always-on and
// reach OpenHands only through the shared AGENTS.md entry-point this
// adapter never writes itself (see openhands.go); r4 carries a `globs`
// value and becomes a path-triggered rule, landing at
// `.agents/skills/r4.md` (see path_rules.go).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindRule, Name: "r4", Path: "rules/r4.md", Meta: map[string]any{"globs": "src/**"}, Body: "rule 4 body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}},
		},
		{
			Kind: spec.KindMCP, Name: "sse-server",
			Meta: map[string]any{"type": "sse", "url": "https://example.test/sse"},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp"},
		},
		{
			Kind: spec.KindEnvironment, Name: "default", Path: "environments/default.yaml",
			Meta: map[string]any{"install": "go mod download"},
		},
		{
			Kind: spec.KindHook, Name: "guard", Path: "hooks/guard.yaml",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "terminal", "command": "hooks/guard.sh", "timeout": 10},
		},
	}
	return spec.NewBundle(entries)
}
