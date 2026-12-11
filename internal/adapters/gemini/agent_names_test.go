package gemini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmitAgents_NotesNamesGeminiWillNotLoad(t *testing.T) {
	notes, buf := adaptertest.NewNotes()
	dir := t.TempDir()
	agents := []spec.Entry{
		{Name: "Code.Reviewer", Path: "agents/Code.Reviewer.md", Body: "x"},
		{Name: "_draft", Path: "agents/_draft.md", Body: "x"},
		{Name: "code-reviewer", Path: "agents/code-reviewer.md", Body: "x"},
		{Name: "code_reviewer", Path: "agents/code_reviewer.md", Body: "x"},
		{Name: "-lead", Path: "agents/-lead.md", Body: "x"},
	}
	if err := New().EmitAgents(emit.NewSession(notes), agents, dir, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	got := buf.String()
	for _, want := range []string{"gemini:", "2 agent", "Code.Reviewer", "_draft", "lowercase"} {
		if !strings.Contains(got, want) {
			t.Errorf("note lacks %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"code-reviewer", "code_reviewer", "-lead"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("note names loadable agent %q:\n%s", unwanted, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "Code.Reviewer.md")); err != nil {
		t.Errorf("the agent is still written: %v", err)
	}
}

func TestAgentNameLoads(t *testing.T) {
	for name, want := range map[string]bool{
		"code-reviewer": true, "code_reviewer": true, "a1": true, "-x": true,
		"Code.Reviewer": false, "_draft": false, "has space": false, "": false, "ünï": false,
	} {
		if got := AgentNameLoads(name); got != want {
			t.Errorf("AgentNameLoads(%q) = %v, want %v", name, got, want)
		}
	}
}
