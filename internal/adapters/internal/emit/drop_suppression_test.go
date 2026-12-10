package emit

import (
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestSuppressKnownCoverageNotesKeepsNewNotesAndFixes(t *testing.T) {
	notes, out := newTestNotes()
	notes.FieldNoOp("codex", spec.KindAgent, "can", 1, "unsupported")
	prior := notes.PendingCoverageNotes()
	known := map[string]bool{DropRecordFingerprint(prior[0]): true}
	notes.FieldNoOp("codex", spec.KindSkill, "argument-hint", 1, "no field")
	notes.coverage.pendingField[len(notes.coverage.pendingField)-1].suggestion = "add guidance"
	if n := notes.SuppressKnownCoverageNotes(known); n != 1 {
		t.Errorf("suppressed %d notes, want 1", n)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(out.String(), "`can`") || !strings.Contains(out.String(), "`argument-hint`") || !strings.Contains(out.String(), "fix:") {
		t.Errorf("unexpected output: %s", out.String())
	}
}

func TestSuppressKnownWarningsKeepsChangedCount(t *testing.T) {
	notes := NewNotes(io.Discard)
	notes.warnings.pending = []pendingWarn{{target: "codex", kind: spec.KindSkill, count: 1}}
	known := map[string]bool{DropRecordFingerprint(notes.PendingCapabilityWarnings()[0]): true}
	notes.warnings.pending = append(notes.warnings.pending, pendingWarn{target: "codex", kind: spec.KindSkill, count: 1})
	notes.warnings.pending = append(notes.warnings.pending, pendingWarn{target: "claude", kind: spec.KindAgent, count: 2})
	if n := notes.SuppressKnownCapabilityWarnings(known); n != 1 {
		t.Errorf("suppressed %d warnings, want 1", n)
	}
	got := notes.PendingCapabilityWarnings()
	if len(got) != 1 || got[0].Target != "claude" {
		t.Errorf("unexpected remaining warnings: %+v", got)
	}
	notes.warnings.pending = []pendingWarn{{target: "codex", kind: spec.KindSkill, count: 2}}
	if n := notes.SuppressKnownCapabilityWarnings(known); n != 0 || len(notes.PendingCapabilityWarnings()) != 1 {
		t.Error("a changed count was suppressed")
	}
}

func TestSuppressKnownCoverageNotesUsesSameRecordsAsSnapshot(t *testing.T) {
	notes := NewNotes(io.Discard)
	notes.CoverageGap("zed", spec.KindAgent, 3, "outputs.zed.rules-file")
	notes.CoverageGap("zed", spec.KindAgent, 3, "outputs.zed.rules-file")
	notes.FieldNoOp("codex", spec.KindAgent, "can", 2, "no allowlist")
	notes.SurfaceGap("copilot", spec.KindHook, 4, "cloud", "not read there")
	notes.Project("project warning")
	records := notes.PendingCoverageNotes()
	known := make(map[string]bool, len(records))
	for _, r := range records {
		known[DropRecordFingerprint(r)] = true
	}
	if got := notes.SuppressKnownCoverageNotes(known); got != len(records) {
		t.Errorf("suppressed %d, want %d", got, len(records))
	}
	if got := notes.PendingCoverageNotes(); len(got) != 0 {
		t.Errorf("records remained: %+v", got)
	}
}
