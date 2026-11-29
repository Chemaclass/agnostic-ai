package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatInProject_RefusesALinkLeadingOutOfTheProject(t *testing.T) {
	project := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "inside.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "link.md")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	if _, err := statInProject(project, "inside.md"); err != nil {
		t.Fatalf("a file in the project must be found: %v", err)
	}
	if _, err := statInProject(project, "link.md"); err == nil {
		t.Fatal("a link leading out of the project must not be followed")
	}
	if _, err := statInProject(project, "../"+filepath.Base(filepath.Dir(outside))+"/secret.md"); err == nil {
		t.Fatal("a path that leaves the project must be refused")
	}
}
