package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// partialNotesProject syncs claude and aider, with a scoped rule so sync
// validates scope output for every configured target, and a skill whose
// variable aider cannot resolve.
func partialNotesProject(t *testing.T) *bytes.Buffer {
	t.Helper()
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, aider]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/rules/api.md"), "---\nname: api\ndescription: API rule\nglobs: [\"api/**\"]\n---\nUse REST.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/skills/foo/SKILL.md"), "---\nname: foo\ndescription: Foo skill\n---\nSee {{$AGENTS_DIR}} for more.\n")
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	return captureNotes(t)
}

func TestSync_PartialRunPrintsNoNoteAboutAnExcludedTarget(t *testing.T) {
	notes := partialNotesProject(t)

	out, errOut, err := runSplit(t, "sync", "-t", "claude")
	if err != nil {
		t.Fatalf("sync -t claude: %v\n%s", err, errOut)
	}
	if strings.Contains(out+errOut+notes.String(), "aider") {
		t.Errorf("sync -t claude printed a note about aider, which is not in the run:\n%s%s%s", out, errOut, notes)
	}
}

func TestSync_FullRunPrintsTheAiderNoteOnce(t *testing.T) {
	notes := partialNotesProject(t)

	out, errOut, err := runSplit(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, errOut)
	}
	if n := strings.Count(out+errOut+notes.String(), "has no effect on aider"); n != 1 {
		t.Errorf("aider note printed %d times, want once:\n%s%s%s", n, out, errOut, notes)
	}
}
