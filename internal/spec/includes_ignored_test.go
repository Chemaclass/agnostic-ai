package spec

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const ignoredSecret = "API_KEY=TOPSECRET1"

// ignoredIncludeProject is a project whose .gitignore ignores .env and
// the personal folder, with a secret in .env and a notes file beside it.
// withGit makes it a Git work tree with the notes file tracked.
func ignoredIncludeProject(t *testing.T, withGit bool) string {
	t.Helper()
	project := t.TempDir()
	testutil.WriteFile(t, filepath.Join(project, ".gitignore"), ".env\n.agnostic-ai/local/\n")
	testutil.WriteFile(t, filepath.Join(project, ".env"), ignoredSecret+"\n")
	testutil.WriteFile(t, filepath.Join(project, "docs", "notes.md"), "Project notes.\n")
	if withGit {
		for _, args := range [][]string{{"init", "-q"}, {"add", ".gitignore", "docs/notes.md"}} {
			if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
				t.Skipf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return project
}

func writeReview(t *testing.T, dir, ref string) string {
	t.Helper()
	path := filepath.Join(dir, "reviews", "rev.md")
	testutil.WriteFile(t, path, "---\nname: rev\ndescription: Review code\n---\nSee:\n@"+ref+"\n")
	return path
}

func TestLoad_AReviewIncludeOfAFileGitIgnoresIsRefused(t *testing.T) {
	project := ignoredIncludeProject(t, true)
	review := writeReview(t, filepath.Join(project, ".agnostic-ai"), ".env")

	_, err := LoadLayered([]Layer{projectLayer(project)})

	if err == nil {
		t.Fatal("want the include of a file Git ignores refused, got nil")
	}
	for _, want := range []string{review, "@.env", filepath.Join(project, ".env"), "Git ignores"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
	if strings.Contains(err.Error(), ignoredSecret) {
		t.Errorf("error leaks the ignored text: %v", err)
	}
}

func TestLoad_AReviewIncludeOfATrackedFileIsInlined(t *testing.T) {
	project := ignoredIncludeProject(t, true)
	writeReview(t, filepath.Join(project, ".agnostic-ai"), "docs/notes.md")

	b, err := LoadLayered([]Layer{projectLayer(project)})

	if err != nil || len(b.Reviews) != 1 {
		t.Fatalf("load: %v", err)
	}
	if !strings.Contains(b.Reviews[0].Body, "Project notes.") {
		t.Errorf("body = %q, want the tracked file inlined", b.Reviews[0].Body)
	}
}

func TestLoad_AReviewIncludeWithoutGitIsInlined(t *testing.T) {
	project := ignoredIncludeProject(t, false)
	writeReview(t, filepath.Join(project, ".agnostic-ai"), ".env")

	b, err := LoadLayered([]Layer{projectLayer(project)})

	if err != nil || len(b.Reviews) != 1 {
		t.Fatalf("load: %v", err)
	}
	if !strings.Contains(b.Reviews[0].Body, ignoredSecret) {
		t.Errorf("body = %q, want the file inlined as before when there is no Git", b.Reviews[0].Body)
	}
}

// No review is exempt for sitting where Git ignores it: a cloned
// repository can point the reviews folder at an ignored folder it fills,
// such as sync's own output, or commit a link to one.
func TestLoad_AReviewInAnIgnoredFolderMayNotIncludeAnIgnoredFile(t *testing.T) {
	project := ignoredIncludeProject(t, true)
	local := filepath.Join(project, ".agnostic-ai", "local")
	writeReview(t, local, ".env")
	layer := Layer{Name: "project", Root: project, IncludeRoot: project, ReadRoot: project, LinkedSources: true, Sources: config.Sources{Reviews: ".agnostic-ai/local/reviews"}}

	_, err := LoadLayered([]Layer{layer})

	if err == nil || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want the include refused, got %v", err)
	}
}

// A disk that ignores letter case opens each of these as an ignored
// file, while Git, asked about the name as written, would not ignore it.
// A committed link beside the file, which sorts first and leads to it,
// must not be asked about instead, and neither must a project root
// reached through a link in another letter case.
func TestLoad_AReviewIncludeSpelledInAnotherCaseIsRefused(t *testing.T) {
	project := ignoredIncludeProject(t, true)
	if _, err := os.Stat(filepath.Join(project, ".ENV")); err != nil {
		t.Skip("the disk tells letter case apart")
	}
	testutil.WriteFile(t, filepath.Join(project, ".gitignore"), ".env\nsecrets/\n")
	testutil.WriteFile(t, filepath.Join(project, "secrets", "key"), ignoredSecret+"\n")
	testutil.SymlinkOrSkip(t, ".env", filepath.Join(project, ".a"))
	testutil.SymlinkOrSkip(t, "secrets", filepath.Join(project, ".s"))
	upper := filepath.Join(filepath.Dir(project), strings.ToUpper(filepath.Base(project)))
	testutil.SymlinkOrSkip(t, upper, filepath.Join(project, "lnk"))
	for _, args := range [][]string{{"config", "core.ignorecase", "false"}, {"add", ".a", ".s", "lnk"}} {
		if out, err := exec.Command("git", append([]string{"-C", project}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, ref := range []string{".ENV", "SECRETS/key", "lnk/.env"} {
		t.Run(ref, func(t *testing.T) {
			writeReview(t, filepath.Join(project, ".agnostic-ai"), ref)
			gitquery.Reset()

			_, err := LoadLayered([]Layer{projectLayer(project)})

			if err == nil || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want the include refused, got %v", err)
			}
		})
	}
}

// An include that is a link Git ignores, to a file Git ignores, passes
// the link rule, which trusts an ignored link, and is refused here.
func TestLoad_AReviewIncludeOfAnIgnoredLinkToAnIgnoredFileIsRefused(t *testing.T) {
	project := ignoredIncludeProject(t, true)
	testutil.WriteFile(t, filepath.Join(project, ".gitignore"), ".env\n.agnostic-ai/local/\nenv-link\n")
	testutil.SymlinkOrSkip(t, ".env", filepath.Join(project, "env-link"))
	writeReview(t, filepath.Join(project, ".agnostic-ai"), "env-link")

	_, err := LoadLayered([]Layer{projectLayer(project)})

	if err == nil || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want the include refused, got %v", err)
	}
	if strings.Contains(err.Error(), ignoredSecret) {
		t.Errorf("error leaks the ignored text: %v", err)
	}
}

// A cloned repository can commit a review in the ignored personal
// folder; Git tracks it, so it is not the user's own.
func TestLoad_ATrackedReviewInTheIgnoredFolderMayNotIncludeAnIgnoredFile(t *testing.T) {
	project := ignoredIncludeProject(t, true)
	local := filepath.Join(project, ".agnostic-ai", "local")
	review := writeReview(t, local, ".env")
	if out, err := exec.Command("git", "-C", project, "add", "-f", review).CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	layer := Layer{Name: "local", Root: local, IncludeRoot: project, ReadRoot: project, LinkedSources: true, Sources: config.Sources{Reviews: "reviews"}}

	_, err := LoadLayered([]Layer{layer})

	if err == nil || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want the include refused, got %v", err)
	}
}
