package importer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// A symlink inside the project is recreated as a link in the copy, so
// both paths keep reading the same file. .git is never copied.
func TestCopyImportPreviewTree_KeepsInProjectSymlinksAndSkipsGit(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	writeFile(t, filepath.Join(src, "AGENTS.md"), "shared\n")
	writeFile(t, filepath.Join(src, ".git", "HEAD"), "ref\n")
	if err := os.Symlink("AGENTS.md", filepath.Join(src, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}

	if _, err := copyImportPreviewTree(src, dst, loadImportTree(src), previewKeep{}); err != nil {
		t.Fatalf("copy: %v", err)
	}

	link, err := os.Readlink(filepath.Join(dst, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("CLAUDE.md should stay a symlink: %v", err)
	}
	if link != "AGENTS.md" {
		t.Errorf("link target=%q, want AGENTS.md", link)
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".git must not be copied: %v", err)
	}
}

func TestRemoveImportPreviewDir_RefusesPathsOutsideTempDir(t *testing.T) {
	victim := filepath.Join(t.TempDir(), importPreviewDirPrefix+"x")
	writeFile(t, filepath.Join(victim, "keep.md"), "keep\n")

	removeImportPreviewDir(victim)
	removeImportPreviewDir("")

	if _, err := os.Stat(filepath.Join(victim, "keep.md")); err != nil {
		t.Errorf("a path outside the temp dir root was deleted: %v", err)
	}
}
