package emit

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A note carries spec names, field names and paths. A newline or an
// escape sequence in one of them must not reach the terminal as written,
// whichever kind of note it rides in.
func TestNotes_ControlCharactersAreEscapedOnOutput(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)

	NoteProject("factory: rename bad\nnote: forged\x1b[2K")
	NoteProject("zed: line\U00002028separator")
	NoteFieldNoOp("claude", spec.KindMCP, "na\rme", 1, "rename evil\rserver")
	NoteCoverageGap("claude", spec.KindAgent, 1, "agent x\ny has no tools")
	FlushCoverageNotes()
	got := strings.TrimRight(buf.String(), "\n")
	if lines := strings.Count(got, "\n") + 1; lines != 4 {
		t.Errorf("want 4 one-line notes, got %d: %q", lines, got)
	}
	if strings.ContainsAny(got, "\x1b\r\U00002028") {
		t.Errorf("control characters reached the output: %q", got)
	}
	for _, want := range []string{`bad\nnote: forged\x1b[2K`, `evil\rserver`, `na\rme`, `x\ny`, `line\u2028separator`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing the escaped text %s in: %q", want, got)
		}
	}
}

// Escaping happens on output only: a path with a newline and one with a
// literal backslash-n are different notes and must both be printed.
func TestNotes_EscapingDoesNotMergeDistinctNotes(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)

	NoteProject("codex: a\nb is skipped")
	NoteProject(`codex: a\nb is skipped`)
	FlushCoverageNotes()
	if got := strings.Count(buf.String(), "is skipped"); got != 2 {
		t.Errorf("want both notes printed, got %d: %q", got, buf.String())
	}
}

// The dropped summary and the accepted-note list print the same text as
// the notes do, so they escape it the same way.
func TestNotes_SummaryAndAcceptedListAreEscaped(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)

	NoteCoverageGap("claude", spec.KindAgent, 1, "agent x\ny has no tools")
	var summary strings.Builder
	RenderDroppedSummary(&summary)
	if got := strings.TrimRight(summary.String(), "\n"); strings.Count(got, "\n") != 1 || !strings.Contains(got, `x\ny`) {
		t.Errorf("want a header and one escaped row, got: %q", got)
	}

	PrintAcceptedNotes([]AcceptedNote{{Text: "a note", Reason: "first line\nsecond line"}})
	if got := strings.TrimRight(buf.String(), "\n"); strings.Count(got, "\n") != 1 || !strings.Contains(got, `first line\nsecond line`) {
		t.Errorf("want the note and its reason on two lines, got: %q", got)
	}
}
