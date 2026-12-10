package gitquery

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestQuery_UsesEachPreviewCopyAndPlannedIgnoreFile(t *testing.T) {
	testutil.HideUserGitSettings(t)
	root := t.TempDir()
	git(t, root, "init", "-q")
	must(t, os.WriteFile(filepath.Join(root, "record.txt"), []byte("tracked\n"), 0o644))
	git(t, root, "add", "record.txt")
	var direct *Query
	var checks sync.WaitGroup
	for _, name := range []string{"first.txt", "second.txt"} {
		copyRoot := t.TempDir()
		must(t, os.WriteFile(filepath.Join(copyRoot, ".gitignore"), []byte(name+"\n"), 0o644))
		queries := direct.WithPlannedIgnore(copyRoot, root).WithCopy(copyRoot, root)
		checks.Go(func() {
			for _, candidate := range []string{"first.txt", "second.txt"} {
				path := filepath.Join(copyRoot, candidate)
				if got, err := queries.IgnoredOrFail(copyRoot, path); err != nil || got != (candidate == name) {
					t.Errorf("preview for %s, ignored %s = %v, %v", name, candidate, got, err)
				}
				if direct.Ignored(root, candidate) {
					t.Errorf("real repository unexpectedly ignores %s", candidate)
				}
			}
			if tracked, err := queries.Tracked(copyRoot, "record.txt"); err != nil || !tracked {
				t.Errorf("preview for %s, tracked record = %v, %v", name, tracked, err)
			}
		})
	}
	checks.Wait()
}
