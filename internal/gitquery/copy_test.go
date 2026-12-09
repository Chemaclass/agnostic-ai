package gitquery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQueryWithCopy_AnswersForTheProject(t *testing.T) {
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

	queries := (&Query{}).WithCopy(copyRoot, project)
	top, err := queries.Toplevel(copyRoot)
	if err != nil || top != copyRoot {
		t.Errorf("Toplevel = %q, %v; want the copy root %q", top, err, copyRoot)
	}
	if tracked, err := queries.Tracked(copyRoot, "tracked.txt"); err != nil || !tracked {
		t.Errorf("Tracked(tracked.txt) = %v, %v", tracked, err)
	}
	if tracked, err := queries.Tracked(copyRoot, "ignored.txt"); err != nil || tracked {
		t.Errorf("Tracked(ignored.txt) = %v, %v", tracked, err)
	}
	if !queries.Ignored(copyRoot, filepath.Join(copyRoot, "ignored.txt")) {
		t.Error("the copy does not ignore what the project ignores")
	}
	if top, err := queries.Toplevel(project); err != nil || filepath.Base(top) != filepath.Base(project) {
		t.Errorf("the project's own answer changed: %q, %v", top, err)
	}

	if _, err := Toplevel(copyRoot); err == nil {
		t.Error("an ordinary lookup still answers for the copy")
	}
}

// A project below the top of its repository has no top level in the copy.
func TestQueryWithCopy_RepositoryAboveTheProjectGivesNoToplevel(t *testing.T) {
	Reset()
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	project := filepath.Join(repo, "app")
	must(t, os.MkdirAll(project, 0o755))
	copyRoot := t.TempDir()

	queries := (&Query{}).WithCopy(copyRoot, project)
	if top, err := queries.Toplevel(copyRoot); err == nil {
		t.Errorf("Toplevel = %q, want no answer", top)
	}
}
