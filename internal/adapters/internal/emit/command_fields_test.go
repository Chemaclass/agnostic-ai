package emit

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestNoteDroppedCommandFields_CountsAnOverrideOnlyWhereTheToolFiltersIt(t *testing.T) {
	command := func(target string, value any) []spec.Entry {
		return []spec.Entry{{Kind: spec.KindCommand, Name: "fix", Meta: map[string]any{
			"allowed-tools": []any{"Read"},
			"x-" + target:   map[string]any{"allowed-tools": value},
		}}}
	}
	for _, c := range []struct {
		name, target string
		value        any
		want         bool
	}{
		{"cursor filters its override block", "cursor", []any{"Read"}, true},
		{"qwen passes its override block through", "qwen", []any{"Read"}, false},
		{"a null override sets nothing", "cursor", nil, false},
		{"claude writes the field", "claude", []any{"Read"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			buf := swapWarnerForNotes(t)
			noteDroppedCommandFields(c.target, command(c.target, c.value))
			FlushCoverageNotes()
			got := strings.Contains(buf.String(), "`allowed-tools` on 1 command has no effect on "+c.target)
			if got != c.want {
				t.Errorf("note present = %v, want %v:\n%s", got, c.want, buf)
			}
		})
	}
}

func TestNoteDroppedCommandFields_ReportsOnlyPopulatedFields(t *testing.T) {
	commands := []spec.Entry{
		{Meta: map[string]any{"allowed-tools": []any{}, "argument-hint": "  ", "model": " "}},
		{Meta: map[string]any{"allowed-tools": " , "}},
		{Meta: map[string]any{"allowed-tools": []any{"Read"}, "argument-hint": "<issue>", "model": "chosen"}},
	}
	buf := swapWarnerForNotes(t)
	noteDroppedCommandFields("qwen", commands)
	FlushCoverageNotes()
	for _, field := range []string{"allowed-tools", "argument-hint", "model"} {
		want := "`" + field + "` on 1 command has no effect on qwen (sync omits this field from the command file)"
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in %s", want, buf)
		}
	}
}
