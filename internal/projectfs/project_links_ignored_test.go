package projectfs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// ignoredLinkProject is a Git project that ignores .env and the private
// folder, with a secret in each and a committed notes file.
func ignoredLinkProject(t *testing.T) string {
	t.Helper()
	testutil.HideUserGitSettings(t)
	project, _ := linkProject(t)
	if out, err := exec.Command("git", "-C", project, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}
	for path, body := range map[string]string{
		".gitignore":         ".env\nprivate/\n",
		".env":               "API_KEY=abc\n",
		"private/notes.md":   "API_KEY=abc\n",
		"docs/notes.md":      "Project notes.\n",
		".agnostic-ai/x.txt": "",
	} {
		full := filepath.Join(project, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

func TestCheckLinkedRead_RefusesALinkToAFileGitIgnores(t *testing.T) {
	project := ignoredLinkProject(t)
	spec := filepath.Join(project, ".agnostic-ai")
	testutil.SymlinkOrSkip(t, filepath.Join("..", ".env"), filepath.Join(spec, "env.md"))
	testutil.SymlinkOrSkip(t, filepath.Join(project, ".env"), filepath.Join(spec, "abs.md"))
	// A repository nested in the project answers for its own files.
	sub := filepath.Join(project, "sub")
	if out, err := exec.Command("git", "-C", project, "init", "-q", "sub").CombinedOutput(); err != nil {
		t.Fatalf("git init sub: %v\n%s", err, out)
	}
	for name, body := range map[string]string{".gitignore": "secret.txt\n", "secret.txt": "API_KEY=abc\n"} {
		if err := os.WriteFile(filepath.Join(sub, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "sub", "secret.txt"), filepath.Join(spec, "sub.md"))

	for _, name := range []string{"env.md", "abs.md", "sub.md"} {
		path := filepath.Join(spec, name)
		err := CheckLinkedRead(path, project)
		if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
			t.Errorf("%s: want a refusal saying Git ignores the target, got %v", name, err)
		}
		if _, err := ReadLinkedFile(path, project); err == nil {
			t.Errorf("%s: ReadLinkedFile read a file Git ignores through a link", name)
		}
	}
}

func TestCheckLinkedRead_KeepsLinksGitHasNoReasonToRefuse(t *testing.T) {
	project := ignoredLinkProject(t)
	spec := filepath.Join(project, ".agnostic-ai")
	testutil.SymlinkOrSkip(t, filepath.Join("..", "docs", "notes.md"), filepath.Join(spec, "notes.md"))
	// A link Git ignores itself, such as one in the personal folder or an
	// installed pack, is the user's own and may lead to an ignored file.
	testutil.SymlinkOrSkip(t, "notes.md", filepath.Join(project, "private", "link.md"))
	// The rule covers files, not folders: a plain file in a folder linked
	// into an ignored folder, as a shared personal folder can be, loads.
	testutil.SymlinkOrSkip(t, filepath.Join("..", "private"), filepath.Join(spec, "local"))

	for _, path := range []string{
		filepath.Join(spec, "notes.md"),
		filepath.Join(project, "private", "link.md"),
		filepath.Join(spec, "local", "notes.md"),
		filepath.Join(project, ".env"), // no link is followed
	} {
		if err := CheckLinkedRead(path, project); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestCheckLinkedRead_KeepsALinkToAnIgnoredNameOutsideGit(t *testing.T) {
	project, _ := linkProject(t)
	for path, body := range map[string]string{".gitignore": ".env\n", ".env": "API_KEY=abc\n"} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(project, "env.md")
	testutil.SymlinkOrSkip(t, ".env", link)
	if err := CheckLinkedRead(link, project); err != nil {
		t.Errorf("outside a Git work tree nothing is ignored: %v", err)
	}
}

// A disk that ignores letter case opens a name spelled with another
// case, or with a look-alike letter such as ſ (U+017F) for s, as the
// file it lists, while Git compares names as written, or folds only
// ASCII letters, so both the link and its target are asked about under
// the names the disk lists.
func TestCheckLinkedRead_RefusesALinkToAnIgnoredFileSpelledAnotherWay(t *testing.T) {
	project := ignoredLinkProject(t)
	spec := filepath.Join(project, ".agnostic-ai")
	for path, body := range map[string]string{".gitignore": ".env\nprivate/\nsecrets\n.agnostic-ai/listed.md\n", "secrets": "API_KEY=abc\n"} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(project, "ſecrets")); err != nil {
		t.Skip("the disk does not open ſ as s")
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "ſecrets"), filepath.Join(spec, "long-s.md"))
	testutil.SymlinkOrSkip(t, filepath.Join("..", ".ENV"), filepath.Join(spec, "upper.md"))
	// The reader names listed.md, which Git ignores, while the disk
	// lists the tracked link as liſted.md: the link must be asked about
	// as listed, or the ignored name would exempt it.
	testutil.SymlinkOrSkip(t, filepath.Join("..", "secrets"), filepath.Join(spec, "liſted.md"))
	for _, args := range [][]string{{"config", "core.ignorecase", "false"}, {"add", "-f", ".agnostic-ai"}} {
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	// A link to a tracked file spelled another way still loads.
	testutil.SymlinkOrSkip(t, filepath.Join("..", "docs", "noteſ.md"), filepath.Join(spec, "tracked.md"))
	if out, err := exec.Command("git", "-C", project, "add", "-f", "docs/notes.md", ".agnostic-ai/tracked.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if err := CheckLinkedRead(filepath.Join(spec, "tracked.md"), project); err != nil {
		t.Errorf("tracked.md: a link to a tracked file must load: %v", err)
	}

	for _, name := range []string{"long-s.md", "upper.md", "listed.md"} {
		path := filepath.Join(spec, name)
		err := CheckLinkedRead(path, project)
		if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
			t.Errorf("%s: want a refusal saying Git ignores the target, got %v", name, err)
		}
		if _, err := ReadLinkedFile(path, project); err == nil {
			t.Errorf("%s: ReadLinkedFile read a file Git ignores through a link", name)
		}
	}
}
