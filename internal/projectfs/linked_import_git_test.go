package projectfs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const gitConfigMarker = "url = https://token@example.com/repo.git"

// gitAboveProject is a repository whose project lives in its sub
// folder, entered as the working folder, with a sibling clone beside the
// project and a shared notes file above it. Both Git configs hold the
// marker.
func gitAboveProject(t *testing.T) (outer string) {
	t.Helper()
	outer = t.TempDir()
	fakeGitDir(t, filepath.Join(outer, ".git"))
	fakeGitDir(t, filepath.Join(outer, "other", ".git"))
	testutil.WriteFile(t, filepath.Join(outer, "CONVENTIONS.md"), "Shared conventions.\n")
	project := filepath.Join(outer, "sub")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, project)
	return outer
}

// fakeGitDir lays out dir as Git lays out a Git directory, with the
// marker in its config.
func fakeGitDir(t *testing.T, dir string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
	testutil.WriteFile(t, filepath.Join(dir, "config"), "[remote \"origin\"]\n\t"+gitConfigMarker+"\n")
	for _, sub := range []string{"objects", "refs"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func assertImportRefusedAsGit(t *testing.T, path string) {
	t.Helper()
	data, err := ReadImportedFile(path, ".")
	refusal, ok := errors.AsType[*LinkRefusal](err)
	if !ok || !strings.Contains(err.Error(), "Git folder") {
		t.Fatalf("%s: want a refusal naming a Git folder, got %v", path, err)
	}
	if refusal.Path != path {
		t.Errorf("%s: the refusal names %q as its path", path, refusal.Path)
	}
	if strings.Contains(err.Error(), gitConfigMarker) || len(data) > 0 {
		t.Errorf("%s: the refusal leaks the Git config: %v %q", path, err, data)
	}
}

// A path may leave the project by its spelling, yet never into a Git
// folder: the outer repository's, or a sibling clone's, config can hold
// a remote URL with a token.
func TestReadImportedFile_RefusesAGitFolderAboveTheProject(t *testing.T) {
	outer := gitAboveProject(t)

	for _, path := range []string{
		filepath.Join("..", ".git", "config"),
		filepath.Join("..", "other", ".git", "config"),
		filepath.Join(outer, ".git", "config"),
		filepath.Join("..", "sub", "..", ".git", "config"),
	} {
		assertImportRefusedAsGit(t, path)
	}
}

// A Git directory need not be named .git: a bare clone, a folder `git
// clone --separate-git-dir` made, or the target of a `.git` link, for
// the outer repository or a clone beside the project, is one too.
func TestReadImportedFile_RefusesAGitDirectoryUnderAnotherName(t *testing.T) {
	outer := gitAboveProject(t)
	if out, err := exec.Command("git", "init", "-q", "--bare", filepath.Join(outer, "mirror.git")).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	fakeGitDir(t, filepath.Join(outer, "store", "other-gd"))
	linked := filepath.Join(t.TempDir(), "realgit")
	fakeGitDir(t, linked)
	testutil.SymlinkOrSkip(t, linked, filepath.Join(outer, "linked", ".git"))

	for _, path := range []string{
		filepath.Join("..", "mirror.git", "config"),
		filepath.Join("..", "store", "other-gd", "config"),
		filepath.Join("..", "linked", ".git", "config"),
		filepath.Join(linked, "config"),
	} {
		assertImportRefusedAsGit(t, path)
	}
}

// The project may be a checkout of its own inside an outer repository
// whose Git directory lies elsewhere.
func TestReadImportedFile_RefusesTheOuterRepositorysSeparateGitDirectory(t *testing.T) {
	outer := gitAboveProject(t)
	gitDir := filepath.Join(t.TempDir(), "repo-git")
	fakeGitDir(t, gitDir)
	if err := os.RemoveAll(filepath.Join(outer, ".git")); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(outer, ".git"), "gitdir: "+gitDir+"\n")
	fakeGitDir(t, filepath.Join(outer, "sub", ".git"))

	assertImportRefusedAsGit(t, filepath.Join(gitDir, "config"))
}

// Only a Git folder is refused: names that merely start like one, above
// the project, still inline.
func TestReadImportedFile_ReadsAFileAboveTheProjectOutsideAGitFolder(t *testing.T) {
	outer := gitAboveProject(t)
	testutil.WriteFile(t, filepath.Join(outer, ".github", "notes.md"), "Shared conventions.\n")
	testutil.WriteFile(t, filepath.Join(outer, "repo.git.bak", "notes.md"), "Shared conventions.\n")
	testutil.RunGit(t, outer, "add", "CONVENTIONS.md", ".github", "repo.git.bak")

	for _, path := range []string{
		filepath.Join("..", "CONVENTIONS.md"),
		filepath.Join("..", ".github", "notes.md"),
		filepath.Join("..", "repo.git.bak", "notes.md"),
	} {
		data, err := ReadImportedFile(path, ".")
		if err != nil || string(data) != "Shared conventions.\n" {
			t.Errorf("%s: want the shared notes read, got %q, %v", path, data, err)
		}
	}
}

// A project may be a worktree added inside a bare clone: the clone's
// files above it are refused, while a sibling worktree's still inline.
// Git builds the layout, so Git accepts each worktree when asked whether
// it ignores a file there.
func TestReadImportedFile_RefusesTheGitDirectoryHoldingTheProject(t *testing.T) {
	tmp := t.TempDir()
	seed := filepath.Join(tmp, "seed")
	testutil.RunGit(t, tmp, "init", "-q", "-b", "main", seed)
	testutil.WriteFile(t, filepath.Join(seed, "docs", "notes.md"), "Shared conventions.\n")
	testutil.RunGit(t, seed, "add", ".")
	testutil.RunGit(t, seed, "commit", "-q", "-m", "seed")
	bare := filepath.Join(tmp, "repo.git")
	testutil.RunGit(t, tmp, "clone", "-q", "--bare", seed, bare)
	testutil.RunGit(t, bare, "config", "remote.origin.url", "https://token@example.com/repo.git")
	testutil.RunGit(t, bare, "worktree", "add", "-q", "main", "main")
	testutil.RunGit(t, bare, "worktree", "add", "-q", "-b", "feature", "feature", "main")
	testutil.Chdir(t, filepath.Join(bare, "main"))
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)

	assertImportRefusedAsGit(t, filepath.Join("..", "config"))
	assertImportRefusedAsGit(t, filepath.Join("..", "info", "..", "config"))
	// An empty .git file there names no Git directory, so it does not
	// make the folder a checkout.
	testutil.WriteFile(t, filepath.Join(bare, "info", ".git"), "")
	testutil.WriteFile(t, filepath.Join(bare, "info", "exclude"), gitConfigMarker+"\n")
	assertImportRefusedAsGit(t, filepath.Join("..", "info", "exclude"))
	data, err := ReadImportedFile(filepath.Join("..", "feature", "docs", "notes.md"), ".")
	if err != nil || string(data) != "Shared conventions.\n" {
		t.Errorf("want the sibling worktree's notes read, got %q, %v", data, err)
	}
}

// An older repository may keep HEAD as a link to a ref that does not
// exist yet, and Git still takes the folder for a Git directory.
func TestReadImportedFile_RefusesAGitDirectoryWhoseHeadIsALink(t *testing.T) {
	outer := gitAboveProject(t)
	gitDir := filepath.Join(outer, "old.git")
	fakeGitDir(t, gitDir)
	if err := os.Remove(filepath.Join(gitDir, "HEAD")); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, "refs/heads/main", filepath.Join(gitDir, "HEAD"))

	assertImportRefusedAsGit(t, filepath.Join("..", "old.git", "config"))
}
