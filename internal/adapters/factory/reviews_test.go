package factory

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_ReviewPreservesHandWrittenSkill(t *testing.T) {
	testutil.TempCwd(t)
	want := "---\nname: review-guidelines\ndescription: Check source.\n---\n\nExisting guidance.\n"
	if err := os.MkdirAll(filepath.Dir(ReviewFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ReviewFile, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	b := spec.NewBundle([]spec.Entry{{Kind: spec.KindReview, Name: "review", Body: "New guidance."}})
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, &config.Config{}, false)
	if err == nil || !strings.Contains(err.Error(), "refusing to overwrite hand-written file") {
		t.Errorf("emit error = %v, want refusal to overwrite", err)
	}
	got, err := os.ReadFile(ReviewFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("hand written guidelines changed:\n%s", got)
	}
}

func TestEmit_ReviewRefusesOrdinarySkillCollision(t *testing.T) {
	testutil.TempCwd(t)
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindReview, Name: "review", Body: "CI guidance."},
		{Kind: spec.KindSkill, Name: ReviewSkillName, Body: "Ordinary skill."},
	})
	cfg := &config.Config{Outputs: map[string]config.Output{"factory": {SkillsDir: ".factory/skills"}}}
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, cfg, false)
	if err == nil || !strings.Contains(err.Error(), "share an output path") {
		t.Errorf("emit error = %v, want collision refusal", err)
	}
	if _, err := os.Stat(ReviewFile); !os.IsNotExist(err) {
		t.Errorf("collision wrote the review file: %v", err)
	}
}
