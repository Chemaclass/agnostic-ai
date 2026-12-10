package emit

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestNoteDroppedAgentFields_ReportsADenyListTheTargetCannotHold(t *testing.T) {
	agents := []spec.Entry{
		{Kind: spec.KindAgent, Name: "rev", Meta: map[string]any{"disallowedTools": []any{"Bash"}, "tools": []any{"Read"}}},
		{Kind: spec.KindAgent, Name: "native", Meta: map[string]any{"disallowedTools": []any{"Bash"}, "x-qwen": map[string]any{"disallowedTools": []any{"run_shell_command", "edit"}}}},
		{Kind: spec.KindAgent, Name: "plain", Meta: map[string]any{}},
	}
	for _, c := range []struct {
		name string
		caps Capabilities
		want bool
	}{
		{"no deny list", Capabilities{Target: "qwen", Supports: []spec.Kind{spec.KindAgent}}, true},
		{"keeps it", Capabilities{Target: "qwen", Supports: []spec.Kind{spec.KindAgent}, AgentFields: []string{"disallowedTools"}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			notes, buf := newTestNotes()
			notes.noteDroppedAgentFields(c.caps, agents)
			notes.FlushCoverageNotes()
			out := buf.String()
			got := strings.Contains(out, "`disallowedTools` on 1 agent has no effect on qwen")
			if got != c.want {
				t.Errorf("note present = %v, want %v:\n%s", got, c.want, out)
			}
		})
	}
}

func TestNoteDroppedAgentFields_CountsOnlyNonemptyDenyLists(t *testing.T) {
	notes, buf := newTestNotes()
	var agents []spec.Entry
	for _, value := range []any{[]any{}, " , ", []any{"", "   "}, nil, "all", "*", []any{"Bash"}} {
		agents = append(agents, spec.Entry{Kind: spec.KindAgent, Meta: map[string]any{"disallowedTools": value}})
	}
	notes.noteDroppedAgentFields(Capabilities{Target: "qwen"}, agents)
	notes.FlushCoverageNotes()
	out := buf.String()
	if !strings.Contains(out, "`disallowedTools` on 3 agents") {
		t.Errorf("expected a note for three nonempty deny lists, got %q", out)
	}
	if strings.Contains(out, "keeps those tools") {
		t.Errorf("note claims to know the agent's effective permissions: %q", out)
	}
}
