package adaptertest

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestNewNotes_KeepsNotesApartFromOtherValues(t *testing.T) {
	t.Parallel()
	notes, buf := NewNotes()
	other, otherBuf := NewNotes()
	notes.CoverageGap("zed", spec.KindHook, 1, "outputs.zed.tasks-file")
	if err := emit.ReportUnsupported(emit.Capabilities{Target: "aider"}, spec.Bundle{Hooks: []spec.Entry{{Name: "h"}}}, emit.OnUnsupportedWarn, emit.NewSession(notes)); err != nil {
		t.Fatal(err)
	}
	if other.PendingCoverageNotesCount() != 0 || other.PendingCapabilityWarningsCount() != 0 {
		t.Error("a second notes value saw the first one's notes")
	}
	notes.FlushCoverageNotes()
	notes.FlushCapabilityWarnings()
	other.FlushCoverageNotes()
	if got := buf.String(); !strings.Contains(got, "1 hook reaches zed only via outputs.zed.tasks-file") || !strings.Contains(got, "1 hook unsupported by aider") {
		t.Errorf("notes output = %q", got)
	}
	if otherBuf.Len() != 0 {
		t.Errorf("second buffer = %q, want empty", otherBuf)
	}
}
