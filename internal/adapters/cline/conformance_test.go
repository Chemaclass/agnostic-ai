package cline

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
				"cline": {WorkflowsDir: recommendedWorkflowsDir},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:  {".clinerules/r1.md", ".clinerules/r2.md", ".clinerules/r3.md"},
			spec.KindAgent: {".cline/agents/alpha.yml", ".cline/agents/beta.yml", ".cline/agents/gamma.yml"},
			spec.KindSkill: {".cline/skills/uno/SKILL.md", ".cline/skills/dos/SKILL.md", ".cline/skills/tres/SKILL.md"},
			spec.KindHook:  {".clinerules/hooks/PostToolUse", ".clinerules/hooks/TaskStart"},
		},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the cline
// adapter declares in caps.Supports (Agent, Skill, Rule, Hook) with
// three specimens per kind.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindRule, Name: "r4", Path: "rules/r4.md", Body: "glob rule body",
			Meta: map[string]any{"globs": "src/components/**,src/hooks/**", "alwaysApply": false},
		},
		{
			Kind: spec.KindRule, Name: "r5", Path: "rules/backend/r5.md",
			Scope: "backend", Body: "scoped rule body",
			Meta: map[string]any{"alwaysApply": false},
		},
		{
			Kind: spec.KindRule, Name: "r6", Path: "rules/r6.md", Body: "unscopable rule body",
			Meta: map[string]any{"description": "Applies to API design", "alwaysApply": false},
		},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindHook, Name: "fmt-go", Path: "hooks/fmt-go.yaml",
			Meta: map[string]any{"event": "PostToolUse", "matcher": "Edit", "command": "gofmt -w ."},
		},
		{
			Kind: spec.KindHook, Name: "lint-go", Path: "hooks/lint-go.yaml",
			Meta: map[string]any{"event": "posttooluse", "command": "go vet ./..."},
		},
		{
			Kind: spec.KindHook, Name: "greet", Path: "hooks/greet.yaml",
			Meta: map[string]any{"event": "TaskStart", "command": "echo start", "timeout": 30},
		},
	}
	return spec.NewBundle(entries)
}
