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

	noteReservedNames(entry(spec.KindSkill, "computer-use"), nil, entry(spec.KindMCP, "Claude Preview"))
	emit.FlushCoverageNotes()
	got := buf.String()
	if strings.Count(got, "`name`") != 2 || !strings.Contains(got, "does not load a skill") || !strings.Contains(got, "skips a server") {
		t.Errorf("want one note for the skill and one for the server, got: %s", got)
	}
}
