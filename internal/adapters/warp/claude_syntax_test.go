package warp_test

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestWarpExpandsArgumentPlaceholdersInSkills(t *testing.T) {
	for _, syntax := range []spec.ClaudeSyntax{spec.ClaudeArguments, spec.ClaudePositional} {
		if !adapters.ExpandsClaudeSyntax("warp", spec.KindSkill, syntax) {
			t.Errorf("warp substitutes %v in a skill body", syntax)
		}
	}
	if adapters.ExpandsClaudeSyntax("warp", spec.KindSkill, spec.ClaudeShell) {
		t.Error("warp does not run shell lines in a skill body")
	}
	if adapters.ExpandsClaudeSyntax("warp", spec.KindCommand, spec.ClaudeArguments) {
		t.Error("warp has no commands")
	}
}
