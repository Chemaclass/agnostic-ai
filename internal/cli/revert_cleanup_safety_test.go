package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Two output paths can name one file through a linked folder, as shared
// skills do. Revert handles such a file once: a second pass finds no
// backup and, with --force, deletes what the first pass restored.
func TestAlreadyHandled_SeesOneFileBehindALinkedFolder(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	if err := os.MkdirAll(filepath.Join(".agents", "skills", "review"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", ".agents", "skills", "review"), filepath.Join(".claude", "skills", "review")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	seen := map[string]bool{}
	if alreadyHandled(seen, filepath.Join(".claude", "skills", "review", "SKILL.md")) {
		t.Fatal("the first path was reported as handled")
	}
	if !alreadyHandled(seen, filepath.Join(".agents", "skills", "review", "SKILL.md")) {
		t.Error("the same file through its real folder was not reported as handled")
	}
	if alreadyHandled(seen, filepath.Join(".agents", "skills", "other", "SKILL.md")) {
		t.Error("another file was reported as handled")
	}
}

// The instructions file under the source folder is the user's, and sync
// never backs it up, so a .bak beside it is no sync backup.
func TestCleanupCmd_KeepsABackupInTheSourceFolder(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	path := filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md.bak")
	if err := os.WriteFile(path, []byte("my notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd("test")
	root.SetArgs([]string{"cleanup"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("cleanup removed a file in the source folder: %v", err)
	}
}

// Cleanup deletes files sync may be writing, so it waits its turn like
// sync and revert.
func TestCleanupCmd_RefusesWhileAnotherCommandHoldsTheProject(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	lock, err := acquireProjectLock(".", "sync")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	root := NewRootCmd("test")
	root.SetArgs([]string{"cleanup"})
	if err := root.Execute(); err == nil {
		t.Error("cleanup ran while another command held the project lock")
	}
	dry := NewRootCmd("test")
	dry.SetArgs([]string{"cleanup", "--dry-run"})
	if err := dry.Execute(); err != nil {
		t.Errorf("a dry run writes nothing and needs no lock: %v", err)
	}
}
