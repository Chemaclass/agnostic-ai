package claude

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Claude Code skips a server or skill under one of its own names and
// says so only at start-up, so sync has to say it first.
func TestNoteReservedNames(t *testing.T) {
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	entry := func(kind spec.Kind, name string) []spec.Entry {
		return []spec.Entry{{Kind: kind, Name: name}}
	}
	noteReservedNames(entry(spec.KindSkill, "review"), entry(spec.KindCommand, "ship"), entry(spec.KindMCP, "github"))
	emit.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Fatalf("free names must raise no note, got: %s", buf.String())
	}

	override := []spec.Entry{{Kind: spec.KindSkill, Name: "review", Meta: map[string]any{"x-claude": map[string]any{"name": "anthropic-skills"}}}}
	noteReservedNames(append(entry(spec.KindSkill, "computer-use"), override...), nil, entry(spec.KindMCP, "Claude Preview"))
	emit.FlushCoverageNotes()
	got := buf.String()
	for _, want := range []string{`rename: skill "review"`, `used there: skill "computer-use"`, "`name` on 1 mcp", `rename "Claude Preview"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in: %s", want, got)
		}
	}
}

// A spec name may hold a newline. The note must not let it start a line
// of its own in the sync output.
func TestNoteReservedNames_QuotesTheSpecName(t *testing.T) {
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	noteReservedNames([]spec.Entry{{Kind: spec.KindSkill, Name: "bad\nnote: forged", Meta: map[string]any{"x-claude": map[string]any{"name": "anthropic-skills"}}}}, nil, nil)
	emit.FlushCoverageNotes()
	if got := strings.TrimRight(buf.String(), "\n"); strings.Count(got, "\n") != 0 {
		t.Errorf("the note must stay on one line, got: %q", got)
	}
}
