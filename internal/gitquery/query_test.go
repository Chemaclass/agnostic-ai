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

func TestQueryProjectGitFor_AnswersForItsCopyHoweverItIsSpelled(t *testing.T) {
	base := t.TempDir()
	copyRoot := filepath.Join(base, "copy")
	must(t, os.Mkdir(copyRoot, 0o755))
	answer := ProjectGit{CommonDir: "/project/.git", Personal: "repo"}
	queries := (*Query)(nil).WithProjectGit(copyRoot, answer)
	link := filepath.Join(t.TempDir(), "link")
	testutil.SymlinkOrSkip(t, copyRoot, link)
	testutil.Chdir(t, base)

	for _, root := range []string{copyRoot, "copy", "./copy/", link} {
		if got, ok := queries.ProjectGitFor(root); !ok || got != answer {
			t.Errorf("ProjectGitFor(%q) = %+v, %v; want %+v", root, got, ok, answer)
		}
	}
	for _, root := range []string{base, filepath.Join(copyRoot, "sub"), t.TempDir()} {
		if got, ok := queries.ProjectGitFor(root); ok {
			t.Errorf("ProjectGitFor(%q) = %+v; want no answer", root, got)
		}
	}
	var direct *Query
	if _, ok := direct.ProjectGitFor(copyRoot); ok {
		t.Error("a nil query answers")
	}
	if _, ok := direct.WithPlannedIgnore(copyRoot, base).ProjectGitFor(copyRoot); ok {
		t.Error("a query without an answer answers")
	}
	if got, ok := queries.WithPlannedIgnore(copyRoot, base).WithCopy(copyRoot, base).ProjectGitFor(copyRoot); !ok || got != answer {
		t.Errorf("a derived query lost the answer: %+v, %v", got, ok)
	}
}

func TestQueryProjectGitFor_TwoCopiesHoldTheirOwnAnswers(t *testing.T) {
	var checks sync.WaitGroup
	for _, common := range []string{"/one/.git", "/two/.git"} {
		copyRoot := t.TempDir()
		queries := (*Query)(nil).WithProjectGit(copyRoot, ProjectGit{CommonDir: common})
		checks.Go(func() {
			for range 100 {
				if got, ok := queries.ProjectGitFor(copyRoot); !ok || got.CommonDir != common {
					t.Errorf("copy for %s answered %+v, %v", common, got, ok)
					return
				}
			}
		})
	}
	checks.Wait()
}
