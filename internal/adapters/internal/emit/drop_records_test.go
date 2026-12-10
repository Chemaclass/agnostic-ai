package emit

import (
	"io"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestPendingCoverageNotes_OrderDoesNotDependOnAppendOrder(t *testing.T) {
	notes := NewNotes(io.Discard)
	notes.SurfaceGap("cursor", spec.KindHook, 1, "Cursor cloud agent", "reason")
	notes.Project("zeta overlaps")
	notes.SurfaceGap("copilot", spec.KindHook, 1, "Copilot cloud agent", "reason")
	notes.Project("alpha overlaps")

	notes.OrderBufferedDropsByTarget([]string{"copilot", "cursor"})
	got := notes.PendingCoverageNotes()

	want := []string{"copilot", "cursor", projectNoteTarget, projectNoteTarget}
	if len(got) != len(want) {
		t.Fatalf("notes = %+v, want %d", got, len(want))
	}
	for i, target := range want {
		if got[i].Target != target {
			t.Errorf("notes[%d].Target = %q, want %q", i, got[i].Target, target)
		}
	}
	if got[2].Message != "alpha overlaps" || got[3].Message != "zeta overlaps" {
		t.Errorf("project notes = %q, %q; want sorted", got[2].Message, got[3].Message)
	}
	if again := notes.PendingCoverageNotes(); len(again) != len(got) {
		t.Errorf("reading must not clear the buffer: got %d, then %d", len(got), len(again))
	}
}
