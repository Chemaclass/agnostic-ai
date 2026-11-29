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
	prev := emit.Warner
	emit.Warner = buf
	t.Cleanup(func() { emit.Warner = prev })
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
	for _, want := range []string{"1 skill(s) or command(s) use the name anthropic-skills", "on a Mac with computer use on", "skips a server"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in: %s", want, got)
		}
	}
}
