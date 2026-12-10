package zed

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_Conformance(t *testing.T) {
	tasksOnly := &config.Config{
		Outputs: map[string]config.Output{
			"zed": {TasksFile: ".zed/tasks.json"},
		},
	}
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		Config: &config.Config{
			Outputs: map[string]config.Output{
				"zed": {TasksFile: ".zed/tasks.json", RulesFile: ".rules"},
			},
		},
		NoWarningsConfig: tasksOnly,
		HeaderConfig:     tasksOnly,
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:  {".rules"},
			spec.KindSkill: {".agents/skills/uno/SKILL.md"},
			spec.KindMCP:   {".zed/settings.json"},
			spec.KindHook:  {".zed/tasks.json"},
		},
		ExpectedText: map[spec.Kind]adaptertest.FileText{
			spec.KindAgent: {Path: ".rules", AnyOf: []string{"### Agent: alpha", "### Agent: beta", "### Agent: gamma"}},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindHook, Name: "fmt-go",
			Meta: map[string]any{
				"event": "PostToolUse", "matcher": "Edit", "command": "gofmt -w",
				"x-zed": map[string]any{"cwd": "$ZED_WORKTREE_ROOT", "shell": "bash"},
			},
		},
		{
			Kind: spec.KindHook, Name: "lint-pre",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "Write", "command": "echo pre"},
		},
		{
			Kind: spec.KindHook, Name: "session-start",
			Meta: map[string]any{"event": "SessionStart", "command": "echo session"},
		},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}, "timeout": 15000},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"x-zed": map[string]any{"timeout": 90},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
	}
	return spec.NewBundle(entries)
}
