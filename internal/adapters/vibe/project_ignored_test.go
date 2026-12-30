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

func TestEmit_NotesSettingsVibeIgnoresInAProject(t *testing.T) {
	cases := map[string]struct {
		native map[string]any
		want   []string
		absent []string
	}{
		"keep processes":    {map[string]any{"headless_keep_processes": false}, []string{"headless_keep_processes"}, []string{"enable_telemetry"}},
		"telemetry on":      {map[string]any{"enable_telemetry": true}, []string{"enable_telemetry"}, []string{"headless_keep_processes"}},
		"telemetry off":     {map[string]any{"enable_telemetry": false}, nil, []string{"enable_telemetry"}},
		"collector address": {map[string]any{"otel_endpoint": "https://example.com"}, nil, []string{"otel_endpoint"}},
	}
	for name, tc := range cases {
		for kind, entry := range map[spec.Kind]spec.Entry{
			spec.KindSettings: {Kind: spec.KindSettings, Name: "settings", Meta: map[string]any{"x-vibe": tc.native}},
			spec.KindAgent:    {Kind: spec.KindAgent, Name: "reviewer", Body: "Review.", Meta: map[string]any{"x-vibe": tc.native}},
		} {
			t.Run(name+" "+string(kind), func(t *testing.T) {
				testutil.TempCwd(t)
				notes, buf := adaptertest.NewNotes()
				if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
					t.Fatal(err)
				}
				notes.FlushCoverageNotes()
				for _, want := range tc.want {
					if !strings.Contains(buf.String(), want) {
						t.Errorf("no note for %s: %q", want, buf.String())
					}
				}
				for _, absent := range tc.absent {
					if strings.Contains(buf.String(), absent) {
						t.Errorf("unexpected note for %s: %q", absent, buf.String())
					}
				}
			})
		}
	}
}

func TestEmitAgents_NoProjectNoteForAUserAgent(t *testing.T) {
	notes, buf := adaptertest.NewNotes()
	sess := emit.NewSession(notes)
	sess.SetUserTier()
	sess.StartCapture()
	a := spec.Entry{Kind: spec.KindAgent, Name: "reviewer", Body: "Review.", Meta: map[string]any{"x-vibe": map[string]any{"headless_keep_processes": false, "enable_telemetry": true}}}
	if err := New().EmitAgents(sess, []spec.Entry{a}, t.TempDir(), false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if buf.Len() > 0 {
		t.Errorf("unexpected note: %q", buf.String())
	}
}
