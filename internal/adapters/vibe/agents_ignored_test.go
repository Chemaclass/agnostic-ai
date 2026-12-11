package vibe

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_NotesApprovalKeysVibeIgnoresInAgentFiles(t *testing.T) {
	cases := map[string]struct {
		native map[string]any
		want   string
	}{
		"safety":                  {map[string]any{"safety": "yolo"}, "safety"},
		"bypass_tool_permissions": {map[string]any{"bypass_tool_permissions": true}, "bypass_tool_permissions"},
		"permission always":       {map[string]any{"tools": map[string]any{"bash": map[string]any{"permission": "always"}}}, `permission = "always"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.TempCwd(t)
			notes, buf := adaptertest.NewNotes()
			a := spec.Entry{Kind: spec.KindAgent, Name: "reviewer", Body: "Review.", Meta: map[string]any{"x-vibe": tc.native}}
			if err := New().Emit(emit.NewSession(notes), spec.Bundle{Agents: []spec.Entry{a}}, &config.Config{}, false); err != nil {
				t.Fatalf("emit: %v", err)
			}
			notes.FlushCoverageNotes()
			out := buf.String()
			if !strings.Contains(out, tc.want) || !strings.Contains(out, "ignores") {
				t.Errorf("want a note that Vibe ignores %s in an agent file, got: %q", tc.want, out)
			}
		})
	}
}

func TestEmit_NoApprovalNoteForKeysVibeHonorsInAgentFiles(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	native := map[string]any{"tools": map[string]any{"bash": map[string]any{"permission": "ask"}, "edit": map[string]any{"permission": "never"}}}
	a := spec.Entry{Kind: spec.KindAgent, Name: "reviewer", Body: "Review.", Meta: map[string]any{"x-vibe": native}}
	if err := New().Emit(emit.NewSession(notes), spec.Bundle{Agents: []spec.Entry{a}}, &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "ignores") {
		t.Errorf("ask and never are valid in an agent file, got: %q", buf.String())
	}
}
