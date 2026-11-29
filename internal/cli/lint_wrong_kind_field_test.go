package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintWrongKindFields(t *testing.T) {
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "a1", Path: "a1.md", Meta: map[string]any{"description": []any{"one", "two"}, "model": 5, "tools": "Read"}},
		{Kind: spec.KindAgent, Name: "a2", Path: "a2.md", Meta: map[string]any{"description": "ok", "tools": []any{"Read", 7}, "disallowedTools": map[string]any{"x": "y"}}},
		{Kind: spec.KindCommand, Name: "c1", Path: "c1.md", Meta: map[string]any{"description": map[string]any{"a": "b"}}},
		{Kind: spec.KindSkill, Name: "s1", Path: "s1.md", Meta: map[string]any{"description": 9}},
		{Kind: spec.KindRule, Name: "fine", Path: "r.md", Meta: map[string]any{"description": "text", "globs": []any{"*.go"}}},
		{Kind: spec.KindAgent, Name: "fine", Path: "f.md", Meta: map[string]any{"description": "text", "model": map[string]any{"claude": "opus"}, "tools": []any{"Read", "Edit"}}},
		{Kind: spec.KindAgent, Name: "a3", Path: "a3.md", Meta: map[string]any{"description": "ok", "model": map[string]any{"claude": "opus", "gemini": 5}}},
		{Kind: spec.KindHook, Name: "h", Path: "h.yaml", Meta: map[string]any{"description": 3}},
	}
	got := lintWrongKindFields(entries)
	var lines []string
	for _, f := range got {
		if f.Code != "LINT069" || f.Severity != lintWarn {
			t.Errorf("unexpected finding %+v", f)
		}
		lines = append(lines, f.Path+": "+f.Message)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{
		"a1.md: `description:` is a list",
		"a1.md: `model:` is a number",
		"a2.md: `tools:` holds an entry that is a number",
		"a2.md: `disallowedTools:` is a map",
		"c1.md: `description:` is a map",
		"s1.md: `description:` is a number",
		"a3.md: `model.gemini:` is a number",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if len(got) != 7 {
		t.Errorf("want 7 findings, got %d:\n%s", len(got), all)
	}
	if _, ok := lintCodes["LINT069"]; !ok {
		t.Error("LINT069 has no explain entry")
	}
}
