package zed

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_NotesHookGapWhenTasksFileUnset(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	if err := New().Emit(emit.NewSession(notes), kitSinkBundle(), &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	notes.FlushCoverageNotes()
	if !strings.Contains(buf.String(), "hooks reach zed only via outputs.zed.tasks-file") {
		t.Errorf("expected hook coverage note, got: %s", buf.String())
	}
}

func TestEmit_NoHookNoteWhenTasksFileSet(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	cfg := &config.Config{Outputs: map[string]config.Output{
		"zed": {TasksFile: ".zed/tasks.json"},
	}}
	if err := New().Emit(emit.NewSession(notes), kitSinkBundle(), cfg, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "hooks reach zed") {
		t.Errorf("tasks-file set must suppress the hook note, got: %s", buf.String())
	}
}

// Agents only reach Zed through the legacy merged document, so the gap
// is noted by default and suppressed once outputs.zed.rules-file is set.
func TestEmit_NotesAgentGapWhenRulesFileUnset(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	if err := New().Emit(emit.NewSession(notes), kitSinkBundle(), &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	notes.FlushCoverageNotes()
	if !strings.Contains(buf.String(), "agents reach zed only via outputs.zed.rules-file") {
		t.Errorf("expected agent coverage note, got: %s", buf.String())
	}
}

func TestEmit_NoAgentNoteWhenRulesFileSet(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	cfg := &config.Config{Outputs: map[string]config.Output{
		"zed": {RulesFile: ".rules"},
	}}
	if err := New().Emit(emit.NewSession(notes), kitSinkBundle(), cfg, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "agents reach zed") {
		t.Errorf("rules-file set must suppress the agent note, got: %s", buf.String())
	}
}

func TestEmit_NoHookNoteWhenNoHooks(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "x"},
	})
	if err := New().Emit(emit.NewSession(notes), b, &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	if got := notes.PendingCoverageNotesCount(); got != 0 {
		t.Errorf("no hook specs must buffer no note, count=%d", got)
	}
	notes.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Errorf("expected no output, got: %s", buf.String())
	}
}
