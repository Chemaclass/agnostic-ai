package importer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportPreviewKeepsAbsoluteSourceInsideProject(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "portable", "skills")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nsources:\n  skills: "+filepath.ToSlash(source)+"\n")
	keep := importPreviewKeeps(root)
	found := false
	for _, path := range keep.paths {
		if path == "portable/skills" {
			found = true
		}
	}
	if !found {
		t.Errorf("preview can drop an ignored absolute source inside project: %v", keep.paths)
	}
}

func TestCopyImportAbsoluteSources_ExcludesContainingPreviewRoot(t *testing.T) {
	source := t.TempDir()
	project := t.TempDir()
	preview := filepath.Join(source, "preview")
	shadow := filepath.Join(preview, "project")
	writeFile(t, filepath.Join(shadow, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nsources:\n  rules: "+filepath.ToSlash(source)+"\n")
	writeFile(t, filepath.Join(source, "portable.md"), "Portable rule.\n")
	blocked := filepath.Join(preview, "000-blocked")
	if err := os.Mkdir(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o700) })
	if _, err := os.ReadDir(blocked); err == nil {
		t.Skip("requires directory permission enforcement to bound the old copier")
	}
	copies, err := copyImportAbsoluteSources(project, shadow, preview, previewCopy{}, nil)
	if err != nil {
		t.Fatalf("source copy entered its preview root: %v", err)
	}
	if len(copies) != 1 {
		t.Fatalf("copies = %#v", copies)
	}
	if got := readFile(t, filepath.Join(copies[0].Shadow, "portable.md")); got != "Portable rule.\n" {
		t.Errorf("portable source = %q", got)
	}
	if _, err := os.Stat(filepath.Join(copies[0].Shadow, "preview")); !os.IsNotExist(err) {
		t.Errorf("copied preview root into source copy: %v", err)
	}
}
