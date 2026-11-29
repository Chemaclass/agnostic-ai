package gitquery

import (
	"os"
	"path/filepath"
	"testing"
)

// A copy without a repository answers for the project it copies, and
// stops when the copy is let go.
func TestUseCopy_AnswersForTheProject(t *testing.T) {
	Reset()
	project := t.TempDir()
	git(t, project, "init", "-q")
	must(t, os.WriteFile(filepath.Join(project, ".gitignore"), []byte("ignored.txt\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(project, "tracked.txt"), []byte("x"), 0o644))
	git(t, project, "add", "tracked.txt")
	copyRoot := t.TempDir()

	if _, err := Toplevel(copyRoot); err == nil {
		t.Fatal("a folder without a repository has a top level")
	}
	Reset()

	clear := UseCopy(copyRoot, project)
	top, err := Toplevel(copyRoot)
	if err != nil || top != copyRoot {
		t.Errorf("Toplevel = %q, %v; want the copy root %q", top, err, copyRoot)
	}
	if tracked, err := Tracked(copyRoot, "tracked.txt"); err != nil || !tracked {
		t.Errorf("Tracked(tracked.txt) = %v, %v", tracked, err)
	}
	if tracked, err := Tracked(copyRoot, "ignored.txt"); err != nil || tracked {
		t.Errorf("Tracked(ignored.txt) = %v, %v", tracked, err)
	}
	if !Ignored(copyRoot, filepath.Join(copyRoot, "ignored.txt")) {
		t.Error("the copy does not ignore what the project ignores")
	}
	if top, err := Toplevel(project); err != nil || filepath.Base(top) != filepath.Base(project) {
		t.Errorf("the project's own answer changed: %q, %v", top, err)
	}

	clear()
	Reset()
	if _, err := Toplevel(copyRoot); err == nil {
		t.Error("the copy still answers for the project after it was let go")
	}
}

// A project below the top of its repository has no top level in the copy.
func TestUseCopy_RepositoryAboveTheProjectGivesNoToplevel(t *testing.T) {
	Reset()
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	project := filepath.Join(repo, "app")
	must(t, os.MkdirAll(project, 0o755))
	copyRoot := t.TempDir()

	defer UseCopy(copyRoot, project)()
	if top, err := Toplevel(copyRoot); err == nil {
		t.Errorf("Toplevel = %q, want no answer", top)
	}
}
