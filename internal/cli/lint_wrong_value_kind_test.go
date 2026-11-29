package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A field that is set to the wrong kind of value is not "missing": the
// finding says what it holds and how to write it.
func TestLint_NamesTheKindOfAWrongCommandValue(t *testing.T) {
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "words", Path: "w.yaml", Meta: map[string]any{"command": []any{"npx", "x"}}},
		{Kind: spec.KindMCP, Name: "number", Path: "n.yaml", Meta: map[string]any{"type": "http", "url": 7}},
		{Kind: spec.KindMCP, Name: "none", Path: "m.yaml", Meta: map[string]any{}},
	}
	got := lintMCPMissingRequiredField(mcps, "claude")
	if len(got) != 3 {
		t.Fatalf("want 3 findings, got %+v", got)
	}
	for i, want := range []string{
		"`command:` set to a list, so no target can start it; write the program as text and its arguments under `args:`",
		"`url:` set to a number, so no target can connect to it; write it as text",
		"has no `command:`",
	} {
		if !strings.Contains(got[i].Message, want) {
			t.Errorf("finding %d = %q, want it to contain %q", i, got[i].Message, want)
		}
	}

	hooks := []spec.Entry{
		{Kind: spec.KindHook, Name: "n", Path: "n.yaml", Meta: map[string]any{"event": "Stop", "command": 42}},
		{Kind: spec.KindHook, Name: "m", Path: "m.yaml", Meta: map[string]any{"event": "Stop"}},
		{Kind: spec.KindHook, Name: "l", Path: "l.yaml", Meta: map[string]any{"event": "Stop", "command": []any{42}}},
	}
	issues := hookCommandIssues(hooks)
	if len(issues) != 3 {
		t.Fatalf("want 3 hook issues, got %+v", issues)
	}
	if want := "hook `command:` is a number, so no tool runs it; write the shell command as text"; issues[0].Message != want {
		t.Errorf("message = %q, want %q", issues[0].Message, want)
	}
	if !strings.Contains(issues[1].Message, "hook has no `command`") {
		t.Errorf("a hook with no command keeps its message, got %q", issues[1].Message)
	}
	if want := "hook `command:` lists no shell command as text, so no tool runs it; write each entry as text"; issues[2].Message != want {
		t.Errorf("message = %q, want %q", issues[2].Message, want)
	}
}
