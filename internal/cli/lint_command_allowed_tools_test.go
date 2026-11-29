package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintNearMissKeys_LeavesACommandAllowedToolsAlone(t *testing.T) {
	entries := []spec.Entry{
		{Kind: spec.KindCommand, Name: "fix", Path: "commands/fix.md", Meta: map[string]any{"name": "fix", "allowed-tools": []any{"Read"}}},
		{Kind: spec.KindSkill, Name: "sk", Path: "skills/sk/SKILL.md", Meta: map[string]any{"name": "sk", "allowed-tools": []any{"Read"}}},
	}
	if got := lintNearMissKeys(entries, []string{"claude", "cursor"}); len(got) != 0 {
		t.Errorf("want no finding, got %+v", got)
	}
	agent := []spec.Entry{{Kind: spec.KindAgent, Name: "a", Path: "agents/a.md", Meta: map[string]any{"name": "a", "allowed-tools": []any{"Read"}}}}
	if got := lintNearMissKeys(agent, []string{"cursor"}); len(got) != 1 {
		t.Errorf("an agent has no allowed-tools: want 1 finding, got %+v", got)
	}
}
