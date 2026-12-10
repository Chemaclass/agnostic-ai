package grok

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		Config:  visibleConfig(),
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindRule:     {".grok/rules/style.md"},
			spec.KindAgent:    {".grok/agents/reviewer.md"},
			spec.KindSkill:    {".grok/skills/review/SKILL.md"},
			spec.KindCommand:  {".grok/commands/check.md"},
			spec.KindHook:     {".grok/hooks/guard.json"},
			spec.KindMCP:      {".grok/config.toml"},
			spec.KindSettings: {".grok/config.toml"},
		},
		ExactPaths:         true,
		HeaderlessSuffixes: []string{".json"},
	})
}
