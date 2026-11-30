package emit

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestWriteFileAtomic_ReplacesTheFileWholeAndRecordsIt(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	if err := os.WriteFile("outputs.lock", []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link("outputs.lock", "held"); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	sess := NewSession()
	sess.StartTransaction()
	sess.StartDetailedRecording()

	if err := sess.WriteFileAtomic("outputs.lock", "new\n", false); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile("outputs.lock"); string(got) != "new\n" {
		t.Errorf("outputs.lock = %q", got)
	}
	if got, _ := os.ReadFile("held"); string(got) != "old\n" {
		t.Errorf("the file was rewritten in place: %q", got)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat("outputs.lock"); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, %v; want 0600 kept", info.Mode().Perm(), err)
		}
	}
	writes := sess.StopDetailedRecording()
	if len(writes) != 1 || writes[0].Action != "update" || writes[0].Sum != ContentSum("new\n") {
		t.Errorf("recorded writes = %+v, want one update", writes)
	}
	if err := sess.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile("outputs.lock"); string(got) != "old\n" {
		t.Errorf("rollback left %q", got)
	}
}

func TestWriteFileAtomic_KeepsAnInProjectLink(t *testing.T) {
	linkProject(t)
	if err := os.WriteFile("real.lock", []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, "real.lock", "outputs.lock")

	if err := NewSession().WriteFileAtomic("outputs.lock", "new\n", false); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat("outputs.lock"); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v", err)
	}
	if got, _ := os.ReadFile("real.lock"); string(got) != "new\n" {
		t.Errorf("real.lock = %q", got)
	}
}

func TestWriteFileAtomic_RefusesAFolderLinkedOutsideTheProject(t *testing.T) {
	_, outside := linkProject(t)
	external := filepath.Join(outside, "outputs.lock")
	if err := os.WriteFile(external, []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(external)
	if err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, outside, ".agnostic-ai")

	err = NewSession().WriteFileAtomic(filepath.Join(".agnostic-ai", "outputs.lock"), "new\n", false)

	wantLinkRefusal(t, err, ".agnostic-ai", "outside the project")
	after, statErr := os.Stat(external)
	if statErr != nil || !os.SameFile(before, after) {
		t.Errorf("the external file was replaced: %v", statErr)
	}
	if got, _ := os.ReadFile(external); string(got) != "theirs\n" {
		t.Errorf("external file = %q", got)
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 1 {
		t.Errorf("%s holds %v, want only outputs.lock", outside, entries)
	}
}
