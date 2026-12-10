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

// ignoredImportProject is ignoredLinkProject entered as the working
// folder, as sync reads `@path` lines from it, with the notes file
// tracked and the Git answers cleared.
func ignoredImportProject(t *testing.T) string {
	t.Helper()
	project := ignoredLinkProject(t)
	if out, err := exec.Command("git", "-C", project, "add", ".gitignore", "docs/notes.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	testutil.Chdir(t, project)
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return project
}

func assertImportRefusedAsIgnored(t *testing.T, path string) {
	t.Helper()
	data, err := ReadImportedFile(path, ".")
	refusal, ok := errors.AsType[*LinkRefusal](err)
	if !ok || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("%s: want a refusal saying Git ignores the file, got %v", path, err)
	}
	if refusal.Path != path {
		t.Errorf("%s: the refusal names %q as its path", path, refusal.Path)
	}
	if strings.Contains(err.Error(), "API_KEY") || len(data) > 0 {
		t.Errorf("%s: the refusal leaks the ignored text: %v %q", path, err, data)
	}
}

func TestReadImportedFile_RefusesAFileGitIgnores(t *testing.T) {
	ignoredImportProject(t)
	// A link Git ignores, to a file Git ignores, passes the link rule,
	// which trusts an ignored link, and is refused here.
	testutil.SymlinkOrSkip(t, filepath.Join("..", ".env"), filepath.Join("private", "env.md"))

	for _, path := range []string{".env", filepath.Join("private", "notes.md"), filepath.Join("private", "env.md")} {
		assertImportRefusedAsIgnored(t, path)
	}
}

// A project inside a larger repository may import a file above it, and
// the repository that holds the file answers for it.
func TestReadImportedFile_RefusesAFileAboveTheProjectThatGitIgnores(t *testing.T) {
	repo := ignoredImportProject(t)
	project := filepath.Join(repo, "sub")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, project)

	assertImportRefusedAsIgnored(t, filepath.Join("..", ".env"))
}

// A disk that ignores letter case opens .ENV as .env, while Git, asked
// about the name as written, does not ignore it.
func TestReadImportedFile_RefusesAnIgnoredFileSpelledInAnotherCase(t *testing.T) {
	project := ignoredImportProject(t)
	if _, err := os.Stat(filepath.Join(project, ".ENV")); err != nil {
		t.Skip("the disk tells letter case apart")
	}
	if out, err := exec.Command("git", "-C", project, "config", "core.ignorecase", "false").CombinedOutput(); err != nil {
		t.Fatalf("git config: %v\n%s", err, out)
	}

	assertImportRefusedAsIgnored(t, ".ENV")
}

func TestReadImportedFile_ReadsATrackedFile(t *testing.T) {
	project := ignoredImportProject(t)
	// A tracked file is never ignored, even where a pattern matches it.
	if err := os.WriteFile(filepath.Join(project, "private", "shared.md"), []byte("Shared.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", project, "add", "-f", "private/shared.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}

	for _, path := range []string{filepath.Join("docs", "notes.md"), filepath.Join("private", "shared.md")} {
		if _, err := ReadImportedFile(path, "."); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestReadImportedFile_ReadsAnIgnoredNameOutsideGit(t *testing.T) {
	project, _ := linkProject(t)
	for path, body := range map[string]string{".gitignore": ".env\n", ".env": "API_KEY=abc\n"} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Chdir(t, project)
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)

	if _, err := ReadImportedFile(".env", "."); err != nil {
		t.Errorf("outside a Git work tree nothing is ignored: %v", err)
	}
}
