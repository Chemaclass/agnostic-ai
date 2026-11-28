package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// doctor --fix rewrites outputs and the ledger, so it waits its turn
// like sync and revert. A plain doctor writes nothing and still runs.
func TestDoctorFix_RefusesWhileAnotherCommandHoldsTheProject(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	rule := filepath.Join(dir, ".claude", "rules", "r1.md")
	if err := os.WriteFile(rule, []byte("hand-edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock, err := acquireProjectLock(".", "sync")
	if err != nil {
		t.Fatal(err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"doctor", "-t", "claude", "--fix"})
	if err := root.Execute(); err == nil {
		t.Error("doctor --fix ran while another command held the project lock")
	}
	if got, _ := os.ReadFile(rule); string(got) != "hand-edited\n" {
		t.Errorf("doctor --fix wrote %q while the project was locked", got)
	}

	_ = lock.Close()
	root = NewRootCmd("test")
	root.SetArgs([]string{"doctor", "-t", "claude", "--fix"})
	if err := root.Execute(); err != nil {
		t.Errorf("doctor --fix after the lock was released: %v", err)
	}
}
