package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestCollapseWebPairs_PreservesSurroundingText(t *testing.T) {
	for before, want := range map[string]string{
		"tools: [Read, WebFetch, WebSearch] # keep\nother: ok\n": "tools: [Read, web] # keep\nother: ok\n",
		"tools:\n  - WebFetch\n  - WebSearch\n  - Grep\n":        "tools:\n  - web\n  - Grep\n",
		"tools: [WebSearch, WebFetch]\n":                         "tools: [WebSearch, WebFetch]\n",
	} {
		got, err := collapseWebPairs(before, []string{"tools"})
		if err != nil || got != want {
			t.Errorf("rewrite = %q, %v; want %q", got, err, want)
		}
	}
}

func TestLintNeutralCapabilities_ReportsExactAliases(t *testing.T) {
	b := spec.Bundle{Skills: []spec.Entry{{Kind: spec.KindSkill, Path: "s.md", Meta: map[string]any{"allowed-tools": []any{"Read", "WebFetch", "shell"}}}}}
	got := lintNeutralCapabilities(b)
	if len(got) != 1 || got[0].Code != "LINT037" || !strings.Contains(got[0].Message, "use read instead of Read") {
		t.Errorf("findings = %v", got)
	}
}

func TestLintNeutralCapabilities_ScalarSuggestionKeepsCommandCommas(t *testing.T) {
	bundle := spec.Bundle{Skills: []spec.Entry{{Kind: spec.KindSkill, Meta: map[string]any{"allowed-tools": "Bash(git log --format=%h,%s)"}}}}
	findings := lintNeutralCapabilities(bundle)
	if len(findings) != 1 || !strings.Contains(findings[0].Message, "shell(git log --format=%h,%s)") {
		t.Errorf("findings = %v", findings)
	}
}

func TestExplainToolList_KeepsCommandCommas(t *testing.T) {
	got := explainToolList("Read, Bash(git log --format=%h,%s)")
	if len(got) != 2 || got[1] != "Bash(git log --format=%h,%s)" {
		t.Errorf("tools = %v", got)
	}
}
