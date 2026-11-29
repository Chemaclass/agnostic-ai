package factory

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Factory's subagents page limits a droid name to lowercase letters,
// digits, - and _, and its validator reports anything else at load.
func TestNoteInvalidDroidNames(t *testing.T) {
	buf := &strings.Builder{}
	prev := emit.Warner
	emit.Warner = buf
	t.Cleanup(func() { emit.Warner = prev })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	agent := func(name string) spec.Entry {
		return spec.Entry{Kind: spec.KindAgent, Name: name, Body: "Review the diff."}
	}
	noteInvalidDroidNames([]spec.Entry{agent("code-reviewer"), agent("lint_fixer2")})
	emit.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Fatalf("valid names must raise no note, got: %s", buf.String())
	}

	noteInvalidDroidNames([]spec.Entry{agent("My.Agent"), agent("ok")})
	emit.FlushCoverageNotes()
	if got := buf.String(); !strings.Contains(got, "`name` on 1 agent") || !strings.Contains(got, "lowercase letters") {
		t.Errorf("want one note on the invalid name, got: %s", got)
	}
}
