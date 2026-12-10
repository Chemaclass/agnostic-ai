package projectfs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// bareLookingFolder turns sub, inside the project's work tree, into a
// folder Git reads as a bare repository, so `git -C sub check-ignore`
// fails instead of answering, and puts an ignored secret in it.
func bareLookingFolder(t *testing.T, project string) string {
	t.Helper()
	sub := filepath.Join(project, "sub")
	if out, err := exec.Command("git", "init", "-q", "--bare", sub).CombinedOutput(); err != nil {
		t.Skipf("git init --bare: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(sub, ".env"), []byte("API_KEY=abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return filepath.Join(sub, ".env")
}

func wantCouldNotCheck(t *testing.T, path string, err error) {
	t.Helper()
	refusal, ok := errors.AsType[*LinkRefusal](err)
	if !ok || refusal.Path != path || !strings.Contains(err.Error(), "Git could not check") {
		t.Errorf("%s: want a refusal naming the file and saying Git could not check it, got %v", path, err)
	}
}

func TestCheckLinkedRead_RefusesALinkWhenGitCannotCheckItsTarget(t *testing.T) {
	project := ignoredLinkProject(t)
	bareLookingFolder(t, project)
	link := filepath.Join(project, ".agnostic-ai", "env.md")
	testutil.SymlinkOrSkip(t, filepath.Join("..", "sub", ".env"), link)

	wantCouldNotCheck(t, link, CheckLinkedRead(link, project))
	if _, err := ReadLinkedFile(link, project); err == nil {
		t.Error("ReadLinkedFile read a file Git could not check")
	}
}

func TestCheckIgnoredInclude_RefusesAFileGitCannotCheck(t *testing.T) {
	project := ignoredLinkProject(t)
	secret := bareLookingFolder(t, project)
	wantCouldNotCheck(t, secret, CheckIgnoredInclude(secret))
}

func TestReadImportedFile_RefusesAFileGitCannotCheck(t *testing.T) {
	project := ignoredLinkProject(t)
	secret := bareLookingFolder(t, project)
	if _, err := ReadImportedFile(secret, project); err == nil {
		t.Error("ReadImportedFile read a file Git could not check")
	} else {
		wantCouldNotCheck(t, secret, err)
	}
}

// fakeGit puts a git on PATH that fails every command with exit 128,
// as Git does in a checkout another user owns (safe.directory).
func fakeGit(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake git is a shell script")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\necho \"fatal: detected dubious ownership in repository\" >&2\nexit 128\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
}

func TestCheckIgnoredInclude_RefusesWhenGitFailsInsideAWorkTree(t *testing.T) {
	project := ignoredLinkProject(t)
	fakeGit(t)
	secret := filepath.Join(project, ".env")
	wantCouldNotCheck(t, secret, CheckIgnoredInclude(secret))
}

func TestCheckIgnoredInclude_KeepsAFileOutsideAnyWorkTreeWhenGitFails(t *testing.T) {
	project, _ := linkProject(t)
	if out, err := exec.Command("git", "-C", project, "rev-parse", "--git-dir").CombinedOutput(); err == nil {
		t.Skipf("the temporary folder is inside a Git work tree: %s", out)
	}
	secret := filepath.Join(project, ".env")
	if err := os.WriteFile(secret, []byte("API_KEY=abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeGit(t)
	if err := CheckIgnoredInclude(secret); err != nil {
		t.Errorf("outside a Git work tree nothing is ignored: %v", err)
	}
}

func TestCheckIgnoredInclude_KeepsAFileWithoutGitOnPath(t *testing.T) {
	project := ignoredLinkProject(t)
	t.Setenv("PATH", t.TempDir())
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	if err := CheckIgnoredInclude(filepath.Join(project, ".env")); err != nil {
		t.Errorf("without Git nothing is ignored: %v", err)
	}
}

// A folder Git reads as a repository prints its own config values in
// the failure, so a cloned repository can make Git print "not a git
// repository", which must not read as no repository.
func TestCheckIgnoredInclude_RefusesWhenTheFailureQuotesTheRepositoryConfig(t *testing.T) {
	project := ignoredLinkProject(t)
	secret := bareLookingFolder(t, project)
	config := "[core]\n\trepositoryformatversion = 1\n[extensions]\n\tobjectFormat = not a git repository\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(secret), "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	wantCouldNotCheck(t, secret, CheckIgnoredInclude(secret))
}

// The link itself is asked too, once its target is ignored.
func TestCheckLinkedRead_RefusesALinkGitCannotCheck(t *testing.T) {
	project := ignoredLinkProject(t)
	secret := bareLookingFolder(t, project)
	if err := os.Remove(secret); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(project, "sub", "env.md")
	testutil.SymlinkOrSkip(t, filepath.Join("..", ".env"), link)
	wantCouldNotCheck(t, link, CheckLinkedRead(link, project))
}

// Git fails inside a .git folder as outside a work tree, so a file
// there keeps its old answer, and the readers refuse it on their own.
func TestCheckIgnoredInclude_KeepsAFileInsideAGitFolder(t *testing.T) {
	project := ignoredLinkProject(t)
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	if err := CheckIgnoredInclude(filepath.Join(project, ".git", "config")); err != nil {
		t.Errorf("a file inside .git is not one Git ignores: %v", err)
	}
}

// The batch asks the outer work tree, which answers for a folder Git
// reads as a bare repository, so it must leave such a path to the check
// that fails closed.
func TestPrimeLinkedReads_LeavesALinkIntoABareLookingFolderToTheCheck(t *testing.T) {
	project := ignoredLinkProject(t)
	bareLookingFolder(t, project)
	link := filepath.Join(project, ".agnostic-ai", "env.md")
	testutil.SymlinkOrSkip(t, filepath.Join("..", "sub", ".env"), link)

	PrimeLinkedReads([]string{link})

	wantCouldNotCheck(t, link, CheckLinkedRead(link, project))
}
