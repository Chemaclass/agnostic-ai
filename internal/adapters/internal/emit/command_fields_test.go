package emit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestNoteDroppedCommandFields_CountsAnOverrideOnlyWhereTheToolFiltersIt(t *testing.T) {
	const target = "custom-command-target"
	command := func(value any) []spec.Entry {
		return []spec.Entry{{Kind: spec.KindCommand, Name: "fix", Meta: map[string]any{
			"allowed-tools": []any{"Read"},
			"x-" + target:   map[string]any{"allowed-tools": value},
		}}}
	}
	for _, c := range []struct {
		name   string
		fields CommandFieldCoverage
		value  any
		want   bool
	}{
		{"filters its override block", CommandFieldCoverage{Dropped: []string{"allowed-tools"}, FiltersOverrides: true}, []any{"Read"}, true},
		{"passes its override block through", CommandFieldCoverage{Dropped: []string{"allowed-tools"}}, []any{"Read"}, false},
		{"a null override sets nothing", CommandFieldCoverage{Dropped: []string{"allowed-tools"}, FiltersOverrides: true}, nil, false},
		{"writes the field", CommandFieldCoverage{}, []any{"Read"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			notes := NewNotes(&buf)
			notes.noteDroppedCommandFields(Capabilities{Target: target, CommandFields: c.fields}, command(c.value))
			notes.FlushCoverageNotes()
			got := strings.Contains(buf.String(), "`allowed-tools` on 1 command has no effect on "+target)
			if got != c.want {
				t.Errorf("note present = %v, want %v:\n%s", got, c.want, buf.String())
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
	var buf bytes.Buffer
	notes := NewNotes(&buf)
	fields := CommandFieldCoverage{Dropped: []string{"allowed-tools", "argument-hint", "model"}}
	notes.noteDroppedCommandFields(Capabilities{Target: "custom-command-target", CommandFields: fields}, commands)
	notes.FlushCoverageNotes()
	for _, field := range []string{"allowed-tools", "argument-hint", "model"} {
		want := "`" + field + "` on 1 command has no effect on custom-command-target (sync omits this field from the command file)"
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in %s", want, buf.String())
		}
	}
}
