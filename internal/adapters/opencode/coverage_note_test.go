package opencode

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Skills emit natively under .opencode/skills/ now, so the old
// emit-skills-as-commands coverage note is gone: nothing is dropped.
func TestEmit_NoSkillNote_SkillsEmitNatively(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	if err := New().Emit(emit.NewSession(notes), kitSinkBundle(), &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "reach opencode") {
		t.Errorf("native skill emission must not note a gap, got: %s", buf.String())
	}
}

func TestEmit_NoNotesWhenNoSkills(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "x"},
	})
	if err := New().Emit(emit.NewSession(notes), b, &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	if got := notes.PendingCoverageNotesCount(); got != 0 {
		t.Errorf("no skill specs must buffer no note, count=%d", got)
	}
	notes.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Errorf("expected no output, got: %s", buf.String())
	}
}
