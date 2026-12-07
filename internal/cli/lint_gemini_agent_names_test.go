package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintGeminiAgentNames_FlagsNamesGeminiSkips(t *testing.T) {
	agent := func(name string) spec.Entry {
		return spec.Entry{Kind: spec.KindAgent, Name: name, Path: "agents/" + name + ".md"}
	}
	b := spec.NewBundle([]spec.Entry{agent("Code.Reviewer"), agent("_draft"), agent("code-reviewer"), agent("code_reviewer")})
	got := lintGeminiAgentNames([]string{"gemini"}, b)
	if len(got) != 2 {
		t.Fatalf("want 2 findings, got %+v", got)
	}
	for i, name := range []string{"Code.Reviewer", "_draft"} {
		if got[i].Code != "LINT073" || got[i].Severity != lintWarn || !strings.Contains(got[i].Message, name) {
			t.Errorf("finding %d = %+v", i, got[i])
		}
	}
	if got := lintGeminiAgentNames([]string{"claude"}, b); len(got) != 0 {
		t.Errorf("gemini not selected, got %+v", got)
	}
}
