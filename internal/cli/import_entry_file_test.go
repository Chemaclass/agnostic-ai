package cli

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
	prevOut := logOut
	logOut = &out
	importAllSkippedEntryFiles = map[string]bool{}
	t.Cleanup(func() {
		logOut = prevOut
		importAllSkippedEntryFiles = nil
	})

	_, err := readEntryFile(root, link)
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal for a link outside the project, got %v", err)
	}
	if strings.Contains(out.String(), "skipped") {
		t.Errorf("noted a refused file as skipped:\n%s", out.String())
	}
}
