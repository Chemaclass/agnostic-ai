package factory

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Factory's subagents page limits a droid name to lowercase letters,
// digits, - and _, and its validator reports anything else at load.
func TestNoteInvalidDroidNames(t *testing.T) {
	notes, buf := adaptertest.NewNotes()

	agent := func(name string) spec.Entry {
		return spec.Entry{Kind: spec.KindAgent, Name: name, Body: "Review the diff."}
	}
	noteInvalidDroidNames([]spec.Entry{agent("code-reviewer"), agent("lint_fixer2")}, notes)
	notes.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Fatalf("valid names must raise no note, got: %s", buf.String())
	}

	noteInvalidDroidNames([]spec.Entry{agent("My.Agent"), agent("ok")}, notes)
	notes.FlushCoverageNotes()
	if got := buf.String(); !strings.Contains(got, "rename My.Agent") || strings.Contains(got, "ok,") {
		t.Errorf("want a note that names the invalid droid alone, got: %s", got)
	}
}
