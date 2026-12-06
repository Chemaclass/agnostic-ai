package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// outsideWorkTreeProject is a Git project entered as the working folder,
// with a file that no work tree holds beside it.
func outsideWorkTreeProject(t *testing.T) (project, outside string) {
	t.Helper()
	base := realTempDir(t)
	project = filepath.Join(base, "project")
	outside = filepath.Join(base, "outside", "creds")
	writeFile(t, outside, "API_KEY=abc\n")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", project, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}
	testutil.Chdir(t, project)
	return project, outside
}

// Outside every work tree Git ignores nothing, so an `@path` spelled out
// of the project to such a file is refused, whether relative or absolute.
func TestReadImportedFile_RefusesAFileOutsideEveryWorkTree(t *testing.T) {
	_, outside := outsideWorkTreeProject(t)

	for _, path := range []string{filepath.Join("..", "outside", "creds"), outside} {
		data, err := ReadImportedFile(path, ".")
		if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
			t.Fatalf("%s: want a refusal, got %q, %v", path, data, err)
		}
		for _, want := range []string{"outside every Git repository", OutsideFoldersKey, LocalOverrideFileName} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal does not name %q: %v", path, want, err)
			}
		}
	}
}

func TestReadImportedFile_ReadsAnOutsideFileTheLocalConfigAllows(t *testing.T) {
	project, _ := outsideWorkTreeProject(t)
	writeFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: [../outside]\n")

	data, err := ReadImportedFile(filepath.Join("..", "outside", "creds"), ".")
	if err != nil || string(data) != "API_KEY=abc\n" {
		t.Fatalf("want the allowed file read, got %q, %v", data, err)
	}
}

// A file in another work tree is that repository's to judge: its ignore
// rules decide, as for a file inside the project.
func TestReadImportedFile_ReadsAFileInAnotherWorkTree(t *testing.T) {
	project, _ := outsideWorkTreeProject(t)
	other := filepath.Join(filepath.Dir(project), "other")
	writeFile(t, filepath.Join(other, "CONVENTIONS.md"), "Shared.\n")
	if out, err := exec.Command("git", "-C", other, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}

	data, err := ReadImportedFile(filepath.Join("..", "other", "CONVENTIONS.md"), ".")
	if err != nil || string(data) != "Shared.\n" {
		t.Fatalf("want the file read, got %q, %v", data, err)
	}
}

// A .git entry Git cannot read holds no work tree, so a file below it
// is not read as one a repository's ignore rules judge.
func TestReadImportedFile_RefusesAFileBelowABrokenGitEntry(t *testing.T) {
	_, outside := outsideWorkTreeProject(t)
	writeFile(t, filepath.Join(filepath.Dir(outside), ".git"), "gitdir: /nowhere/.git/worktrees/gone\n")

	data, err := ReadImportedFile(filepath.Join("..", "outside", "creds"), ".")
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
		t.Fatalf("want a refusal, got %q, %v", data, err)
	}
}

// The allow list lifts the outside-every-repository refusal even where
// Git cannot name the repository holding the file. The ignore check that
// follows still refuses where this Git fails on the broken entry, as
// Git 2.56 does.
func TestReadImportedFile_AllowsAFileBelowABrokenGitEntry(t *testing.T) {
	project, outside := outsideWorkTreeProject(t)
	writeFile(t, filepath.Join(filepath.Dir(outside), ".git"), "gitdir: /nowhere/.git/worktrees/gone\n")
	writeFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: [../outside]\n")

	data, err := ReadImportedFile(filepath.Join("..", "outside", "creds"), ".")
	if err == nil {
		if string(data) != "API_KEY=abc\n" {
			t.Fatalf("want the allowed file read, got %q", data)
		}
		return
	}
	if strings.Contains(err.Error(), OutsideFoldersKey) || !strings.Contains(err.Error(), "Git could not check") {
		t.Fatalf("want the file read or the Git failure named, got %v", err)
	}
}
