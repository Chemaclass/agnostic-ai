package augment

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
			Outputs: map[string]config.Output{"augment": {RulesFile: ".augment-guidelines"}},
		},
		NoWarningsConfig: &config.Config{},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:     {".augment-guidelines", ".augment/rules/r1.md"},
			spec.KindAgent:    {".augment/agents/alpha.md"},
			spec.KindSkill:    {".agents/skills/uno/SKILL.md"},
			spec.KindMCP:      {".augment/settings.json"},
			spec.KindHook:     {".augment/settings.json"},
			spec.KindCommand:  {".augment/commands/review.md"},
			spec.KindIgnore:   {".augmentignore"},
			spec.KindSettings: {".augment/settings.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the augment
// adapter declares in caps.Supports (Rule, Agent, Skill, MCP, Hook).
// The MCP specimens cover both transports the shared
// MCPSchemaServersMap builder renders: stdio (command/args) and remote
// (type/url). The one hook specimen sets `matcher: launch-process`,
// Augment's own tool name and the vendor's own PreToolUse example,
// demonstrating the matcher passes straight through with no coverage
// note, and a `command` ending in `.sh`, satisfying the vendor's
// script-extension requirement (#629).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Meta: map[string]any{"effort": "high"}, Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindCommand, Name: "review", Path: "commands/review.md", Meta: map[string]any{"description": "Review changes"}, Body: "Review the diff."},
		{Kind: spec.KindIgnore, Name: "private", Path: "ignore/private.md", Body: "private/"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}, "cwd": "${WORKSPACE:-/workspace}", "disabled": true},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp"},
		},
		// Absent from the golden tree on purpose: Augment's CLI closes
		// the transport set at stdio, sse, and http, so a ws entry is
		// dropped with a coverage note (#855).
		{
			Kind: spec.KindMCP, Name: "ws-server",
			Meta: map[string]any{"type": "ws", "url": "wss://example.test/mcp"},
		},
		{
			Kind: spec.KindHook, Name: "guard", Path: "hooks/guard.yaml",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "launch-process", "command": "hooks/guard.sh", "timeout": 10},
		},
		{
			Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml",
			Meta: map[string]any{"permissions": map[string]any{
				"allow": []any{"Read", "Bash(npm test:*)"},
				"deny":  []any{"Bash(rm:*)"},
			}},
		},
	}
	return spec.NewBundle(entries)
}
