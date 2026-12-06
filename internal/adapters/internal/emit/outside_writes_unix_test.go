//go:build unix

package emit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The guard resolves a path as the write does: through links in its
// folders, a link at the path (for a write, not a removal), a broken
// link's missing end, and `..`.
func TestRefuseWriteOutsideCopy_FollowsThePathAsTheWriteDoes(t *testing.T) {
	root := testutil.TempCwd(t)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "in"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"out-dir":    outside,
		"out-file":   filepath.Join(outside, "f"),
		"broken":     filepath.Join(outside, "missing", "f"),
		"in/sibling": filepath.Join(root, "in"),
		"in-file":    filepath.Join(root, "in", "f"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	restore := SkipWritesOutsideProject()
	defer restore()

	for _, c := range []struct {
		path          string
		write, remove bool // refused
	}{
		{path: "in/new.md"},
		{path: "in-file"},
		{path: "in/sibling/x"},
		{path: "out-dir/x", write: true, remove: true},
		{path: "out-dir/a/b/c", write: true, remove: true},
		{path: "out-file", write: true},
		{path: "broken", write: true},
		{path: "in/../../x", write: true, remove: true},
		{path: filepath.Join(outside, "abs"), write: true, remove: true},
	} {
		if err := RefuseWriteOutsideCopy(c.path); (err != nil) != c.write {
			t.Errorf("write %s: %v, want refused %v", c.path, err, c.write)
		}
		if err := RefuseRemoveOutsideCopy(c.path); (err != nil) != c.remove {
			t.Errorf("remove %s: %v, want refused %v", c.path, err, c.remove)
		}
	}
	restore()
	if err := RefuseWriteOutsideCopy(filepath.Join(outside, "abs")); err != nil {
		t.Errorf("the guard holds after restore: %v", err)
	}
}
