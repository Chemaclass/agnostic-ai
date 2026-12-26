package importer

import (
	"encoding/json"
	"io"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportFromCodebuddy_ReadsTheSharedSkillsFolder(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	skill := func(folder, name, body string) {
		writeFile(t, filepath.Join(dir, folder, "skills", name, "SKILL.md"), "---\nname: "+name+"\ndescription: "+name+".\n---\n\n"+body+"\n")
	}
	skill(".codebuddy", "own", "own")
	skill(".codebuddy", "both", "codebuddy text")
	skill(".agents", "both", "shared text")
	skill(".agents", "shared", "shared")
	skill(".agents", "from-command", "This skill is a command. Run it only when the user calls it by name, and treat the text they type after the name as its arguments.\n\nrun")
	skill(".agents", "from-agent", "Run this role inline. Set aside the framing of the current task, follow only the instructions below, and say in one line that the role ran inline.\n\nrole")
	cfg := &config.Config{Sources: rootSources(), Targets: []string{"codebuddy"}}

	check := func() {
		t.Helper()
		if err := newImporterForTest(importTestOutput(io.Discard)).ImportFromCodebuddy(dir, cfg); err != nil {
			t.Fatalf("import: %v", err)
		}
		if got := len(mustReadDir(t, filepath.Join(dir, "skills"))); got != 3 {
			t.Errorf("skills = %d, want own, both and shared", got)
		}
		want := "---\ndescription: both.\nname: both\n---\n\ncodebuddy text\n"
		if got := readFile(t, filepath.Join(dir, "skills", "both", "SKILL.md")); got != want {
			t.Errorf("both = %q, want %q", got, want)
		}
	}
	check()

	var entries []spec.Entry
	for _, name := range []string{"both", "own", "shared"} {
		entries = append(entries, spec.Entry{Kind: spec.KindSkill, Name: name, Path: filepath.Join("skills", name, "SKILL.md"),
			Meta: map[string]any{"name": name, "description": name + "."}, MetaKeys: []string{"name", "description"},
			Body: map[string]string{"both": "codebuddy text\n", "own": "own\n", "shared": "shared\n"}[name]})
	}
	if err := adapters.EmitWithProvenance(adapters.NewSession(adapters.DiscardNotes), codebuddy.New(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatalf("sync: %v", err)
	}
	check()
}

func TestImportFromCodebuddy_LeavesASharedSkillSyncWroteForAnotherTool(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	source := "---\nname: cx\ndescription: Codex only.\ntargets: [codex]\n---\n\nbody\n"
	writeFile(t, filepath.Join(dir, "skills", "cx", "SKILL.md"), source)
	written := "---\nname: cx\ndescription: Codex only.\n---\n\n" + header.Line(header.FormatMarkdown) + "\n\nbody\n"
	writeFile(t, filepath.Join(dir, ".agents", "skills", "cx", "SKILL.md"), written)
	state, err := json.Marshal(ledger.SyncStateFile{Version: ledger.SyncStateVersion, OutputSums: map[string]string{".agents/skills/cx/SKILL.md": adapters.ContentSum(written)}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".agnostic-ai", ".sync-state"), string(state))

	if err := newImporterForTest(importTestOutput(io.Discard)).ImportFromCodebuddy(dir, &config.Config{Sources: rootSources()}); err != nil {
		t.Fatalf("import: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, "skills", "cx", "SKILL.md")); got != source {
		t.Errorf("skills/cx = %q, want it untouched", got)
	}
}

// A fresh clone has the committed shared skill but no sync state.
func TestImportFromCodebuddy_KeepsTheSpecOfASharedSkillWithoutSyncState(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	source := "---\nname: cx\ndescription: Codex only.\ntargets: [codex]\n---\n\nbody\n"
	writeFile(t, filepath.Join(dir, "skills", "cx", "SKILL.md"), source)
	written := "---\nname: cx\ndescription: Codex only.\n---\n\n" + header.Line(header.FormatMarkdown) + "\n\nbody\n"
	writeFile(t, filepath.Join(dir, ".agents", "skills", "cx", "SKILL.md"), written)

	if err := newImporterForTest(importTestOutput(io.Discard)).ImportFromCodebuddy(dir, &config.Config{Sources: rootSources()}); err != nil {
		t.Fatalf("import: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, "skills", "cx", "SKILL.md")); got != source {
		t.Errorf("skills/cx = %q, want it untouched", got)
	}
}
