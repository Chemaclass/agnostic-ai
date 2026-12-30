package vibe

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestMCP_DescriptionIsWrittenAsPrompt(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		want any
	}{
		"portable":          {map[string]any{"command": "node", "description": "Search the docs."}, "Search the docs."},
		"native wins":       {map[string]any{"command": "node", "description": "Search the docs.", "x-vibe": map[string]any{"prompt": "Find a page."}}, "Find a page."},
		"empty description": {map[string]any{"command": "node", "description": ""}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			notes, buf := adaptertest.NewNotes()
			records, err := (Adapter{}).UserMCPArrayRecords([]spec.Entry{{Kind: spec.KindMCP, Name: "docs", Meta: tc.meta}}, notes)
			if err != nil {
				t.Fatal(err)
			}
			notes.FlushCoverageNotes()
			if records[0]["prompt"] != tc.want {
				t.Errorf("prompt = %v, want %v", records[0]["prompt"], tc.want)
			}
			if strings.Contains(buf.String(), "description") {
				t.Errorf("unexpected note: %q", buf.String())
			}
		})
	}
}

func TestMCP_NotesADescriptionThatIsNotText(t *testing.T) {
	for name, value := range map[string]any{"list": []any{"docs"}, "number": 7} {
		notes, buf := adaptertest.NewNotes()
		records, err := (Adapter{}).UserMCPArrayRecords([]spec.Entry{{Kind: spec.KindMCP, Name: "docs", Meta: map[string]any{"command": "node", "description": value}}}, notes)
		if err != nil {
			t.Fatal(err)
		}
		notes.FlushCoverageNotes()
		if records[0]["prompt"] != nil || !strings.Contains(buf.String(), "description") {
			t.Errorf("%s: prompt = %v, note = %q", name, records[0]["prompt"], buf.String())
		}
	}
}
