package importer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
)

// An entry file linked outside the project is refused, not skipped,
// under `import all` too (#4566).
func TestReadEntryFile_ImportAllRefusesALinkOutsideTheProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "CLAUDE.md")
	if err := os.WriteFile(outside, []byte("# elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	link := filepath.Join(root, "CLAUDE.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	var out bytes.Buffer
	im := Importer{Run: &ImportRun{Out: runOutput{Verbosity: levelDefault, Out: &out}}}
	im = im.WithImportAll(root)
	_, err := im.readEntryFile(root, link)
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal for a link outside the project, got %v", err)
	}
	if strings.Contains(out.String(), "skipped") {
		t.Errorf("noted a refused file as skipped:\n%s", out.String())
	}
}

func TestImportAll_NotesASkippedEntryOncePerScope(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "AGENTS.md")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ordinary := Importer{Run: &ImportRun{Out: runOutput{Verbosity: levelDefault, Out: &out}}}
	first := ordinary.WithImportAll(root)
	second := ordinary.WithImportAll(root)

	if ordinary.skippedByImportAll(root, path, false) {
		t.Error("named import inherited the import all skip")
	}
	for attempt := range 2 {
		if !first.skippedByImportAll(root, path, false) {
			t.Errorf("import all did not skip the directory on attempt %d", attempt+1)
		}
	}
	if got := strings.Count(out.String(), "not a file inside the project"); got != 1 {
		t.Errorf("first import all printed %d skip notes, want 1. Output: %s", got, &out)
	}
	out.Reset()
	if !second.skippedByImportAll(root, path, false) {
		t.Error("second import all did not skip the directory")
	}
	if got := strings.Count(out.String(), "not a file inside the project"); got != 1 {
		t.Errorf("second import all printed %d skip notes, want 1. Output: %s", got, &out)
	}
}
