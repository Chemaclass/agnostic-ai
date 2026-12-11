package gemini

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmitAgents_RefusesUnmappedRestrictionBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	const previous = "existing agent\n"
	path := filepath.Join(dir, "restricted.md")
	testutil.WriteFile(t, path, previous)
	agent := spec.Entry{Name: "restricted", Path: ".agnostic-ai/agents/restricted.md"}
	for _, tools := range []any{"Task, NotebookEdit", []any{"Task", "NotebookEdit"}} {
		agent.Meta = map[string]any{"tools": tools}
		agents := []spec.Entry{{Name: "first"}, agent}
		err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), agents, dir, false)
		if err == nil {
			t.Errorf("accepted untranslatable restriction %v", tools)
		} else {
			for _, want := range []string{agent.Path, "Task", "NotebookEdit", "x-gemini.tools"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != previous {
		t.Errorf("existing agent = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "first.md")); !os.IsNotExist(err) {
		t.Errorf("earlier agent written before refusal: %v", err)
	}
}

func TestEmitAgents_AcceptsUnrestrictedAndNativeTools(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		meta map[string]any
	}{
		{"absent", nil},
		{"empty-list", map[string]any{"tools": []any{}}},
		{"inherit", map[string]any{"tools": "all"}},
		{"wildcard", map[string]any{"tools": "*"}},
		{"native", map[string]any{"tools": "Task", "x-gemini": map[string]any{"tools": []any{"mcp_*"}}}},
		{"native-null", map[string]any{"tools": "Read", "x-gemini": map[string]any{"tools": nil}}},
	} {
		if err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), []spec.Entry{{Name: tc.name, Meta: tc.meta}}, dir, false); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		got := adaptertest.ReadFile(t, filepath.Join(dir, tc.name+".md"))
		switch tc.name {
		case "native":
			if !strings.Contains(got, "mcp_*") {
				t.Errorf("native override missing from %s", got)
			}
		case "native-null":
			if !strings.Contains(got, "read_file") {
				t.Errorf("portable tool missing from %s", got)
			}
		default:
			if strings.Contains(got, "tools:") {
				t.Errorf("unexpected restriction in %s", got)
			}
		}
	}
}

func TestEmitAgents_RefusesRestrictionWithoutToolNames(t *testing.T) {
	dir := t.TempDir()
	for _, tools := range []any{[]any{false, 15}, " , , ", map[string]any{"task": true}, false} {
		agent := spec.Entry{Name: "review", Path: "agents/review.md", Meta: map[string]any{"tools": tools}}
		err := New().EmitAgents(emit.NewSession(emit.NewNotes(io.Discard)), []spec.Entry{agent}, dir, false)
		if err == nil || !strings.Contains(err.Error(), agent.Path) {
			t.Errorf("tools %v: got %v, want error naming source", tools, err)
		}
	}
}
