package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportWriteFile_RecordsAndSkipsPathsOutsideSandbox(t *testing.T) {
	testutil.TempCwd(t)
	sandbox, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "SKILL.md")
	rec := &importRecorder{}

	files := (projectfs.Access{Writer: atomicfile.NewWriter(sandbox)}).WithPreviewWriteScope(sandbox, nil, nil)
	im := importer{files: files, run: &importRun{recorder: rec}}
	paths := []string{outside, filepath.Join("..", "escape.md")}
	for _, path := range paths {
		if err := im.importWriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s reached disk outside the sandbox: %v", path, err)
		}
	}
	if err := im.importWriteFile("inside.md", []byte("x"), 0o644); err != nil {
		t.Fatalf("write inside: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(sandbox, "inside.md")); err != nil || string(got) != "x" {
		t.Errorf("inside.md = %q, %v, want x", got, err)
	}
	paths = append(paths, "inside.md")
	if len(rec.writes) != len(paths) {
		t.Fatalf("recorded %d writes, want %d", len(rec.writes), len(paths))
	}
	for i, path := range paths {
		if got := rec.writes[i].path; got != filepath.ToSlash(path) {
			t.Errorf("recorded path = %q, want %q", got, path)
		}
	}
}
