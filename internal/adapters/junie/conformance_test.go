package junie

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
			spec.KindAgent:    {".junie/agents/alpha.md", ".junie/agents/beta.md", ".junie/agents/gamma.md"},
			spec.KindSkill:    {".junie/skills/uno/SKILL.md", ".junie/skills/dos/SKILL.md", ".junie/skills/tres/SKILL.md"},
			spec.KindMCP:      {".junie/mcp/mcp.json"},
			spec.KindCommand:  {".junie/commands/cmd-one.md", ".junie/commands/cmd-two.md", ".junie/commands/cmd-three.md"},
			spec.KindIgnore:   {".aiignore"},
			spec.KindSettings: {".junie/config.json"},
		},
		// .junie/AGENTS.md always exists, so only its content proves that
		// rules were inlined (#552).
		ExpectedText: map[spec.Kind]adaptertest.FileText{
			spec.KindRule: {Path: ".junie/AGENTS.md", AnyOf: []string{"### r1", "### r2", "### r3"}},
		},
		// The entry point is written for every bundle; see emitEntryPoint.
		EmptyBundlePaths:   []string{defaultEntryFile},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the junie
// adapter declares in caps.Supports (Agent, Skill, Rule, MCP, Command,
// Ignore) with three specimens per rule/agent/skill/command kind, one
// MCP server, and one ignore spec.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{"model": "example", "effort": "high"}},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "7review", Path: "agents/7review.md", Body: "Review the change."},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindCommand, Name: "cmd-one", Path: "commands/cmd-one.md", Body: "cmd one body"},
		{Kind: spec.KindCommand, Name: "cmd-two", Path: "commands/cmd-two.md", Body: "cmd two body"},
		{Kind: spec.KindCommand, Name: "cmd-three", Path: "commands/cmd-three.md", Body: "cmd three body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}, "timeout": 900000},
		},
		// Emits in the golden tree as `command` alone: Junie documents
		// neither `disabled` nor `description` for mcp.json, and a
		// server read from that file starts enabled whatever it says
		// (#858).
		{
			Kind: spec.KindMCP, Name: "annotated-server",
			Meta: map[string]any{"command": "x", "disabled": true, "description": "notes for humans"},
		},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
	}
	return spec.NewBundle(entries)
}
