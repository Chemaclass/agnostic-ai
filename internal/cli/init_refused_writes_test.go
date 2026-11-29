package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A refused init used to take the project lock first, which created the
// specs folder and a .gitignore block in a project it then left alone.
func TestInit_RefusedOverAnExistingConfigWritesNothing(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	if out, err := runRoot(t, "init", "--all"); err == nil {
		t.Fatalf("init must refuse an existing config:\n%s", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "agnostic-ai.yaml" {
			t.Errorf("a refused init left %s behind", e.Name())
		}
	}
}

// A config symlink whose target is missing is still a config: writing
// through it would create a file outside the project.
func TestInit_RefusesADanglingConfigSymlink(t *testing.T) {
	dir := testutil.TempCwd(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "elsewhere.yaml")
	if err := os.Symlink(target, filepath.Join(dir, "agnostic-ai.yaml")); err != nil {
		t.Skip("symlinks are not available:", err)
	}
	if out, err := runRoot(t, "init", "--all"); err == nil {
		t.Fatalf("init must refuse a config symlink:\n%s", out)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("init wrote through the symlink (%v)", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a refused init left files behind: %v", entries)
	}
}
