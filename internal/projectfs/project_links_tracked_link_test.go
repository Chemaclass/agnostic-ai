package projectfs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The same name, café.md, with its accent as a letter of its own
// (decomposed) and as one letter (precomposed).
const (
	decomposedName  = "café.md"
	precomposedName = "café.md"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// decomposedLinkProject is ignoredLinkProject with a link to .env in the
// spec folder under a decomposed name, and ignore, an ignore line for
// the spec folder. Git precomposes names where it can, as a clone on
// macOS sets it up.
func decomposedLinkProject(t *testing.T, ignore string) (project, link string) {
	t.Helper()
	project = ignoredLinkProject(t)
	if err := os.WriteFile(filepath.Join(project, ".gitignore"), []byte(".env\nprivate/\n.agnostic-ai/"+ignore+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link = filepath.Join(project, ".agnostic-ai", decomposedName)
	testutil.SymlinkOrSkip(t, filepath.Join("..", ".env"), link)
	gitIn(t, project, "config", "core.precomposeunicode", "true")
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return project, link
}

// A repository made on Linux can commit a link under a decomposed name.
// Git on macOS asks its index about the precomposed name, which the
// index does not hold, so an ignore line that matches the precomposed
// name makes Git say it ignores a link it tracks (#4583). Where Git
// does not precompose names, it finds the link in its index itself and
// the refusal holds all the same.
func TestCheckLinkedRead_RefusesATrackedLinkGitLooksUpUnderAnotherSpelling(t *testing.T) {
	for label, ignore := range map[string]string{"precomposed line": precomposedName, "pattern": "caf*.md", "folder": "*"} {
		for _, primed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s primed %v", label, primed), func(t *testing.T) {
				project, link := decomposedLinkProject(t, ignore)
				// As a clone checks it out: the index keeps the name as committed.
				gitIn(t, project, "-c", "core.precomposeunicode=false", "add", "-f", ".agnostic-ai/"+decomposedName)
				if index := gitIn(t, project, "ls-files", "-z", "--", ".agnostic-ai"); !strings.Contains(index, decomposedName) {
					t.Skipf("the disk does not keep the decomposed name: the index holds %q", index)
				}
				paths := []string{link}
				// A disk that opens the precomposed name as the same link.
				if other := filepath.Join(filepath.Dir(link), precomposedName); IsLink(other) {
					paths = append(paths, other)
				}
				if primed {
					PrimeLinkedReads(paths)
				}
				for _, path := range paths {
					err := CheckLinkedRead(path, project)
					if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
						t.Errorf("%q: want a refusal saying Git ignores the target, got %v", path, err)
					}
					if _, err := ReadLinkedFile(path, project); err == nil {
						t.Errorf("%q: ReadLinkedFile read a file Git ignores through a tracked link", path)
					}
				}
			})
		}
	}
}

// A link the index does not hold is the user's own when Git ignores it,
// under whichever spelling the ignore line matches it.
func TestCheckLinkedRead_KeepsAnIgnoredLinkGitDoesNotTrackUnderAnotherSpelling(t *testing.T) {
	for label, ignore := range map[string]string{"precomposed line": precomposedName, "decomposed line": decomposedName, "folder": "*"} {
		for _, primed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s primed %v", label, primed), func(t *testing.T) {
				project, link := decomposedLinkProject(t, ignore)
				// Another link is tracked beside it, to the same file.
				testutil.SymlinkOrSkip(t, filepath.Join("..", ".env"), filepath.Join(project, ".agnostic-ai", "tracked.md"))
				gitIn(t, project, "add", "-f", ".agnostic-ai/tracked.md")
				if err := exec.Command("git", "-C", project, "check-ignore", "-q", "--", link).Run(); err != nil {
					t.Skipf("Git does not ignore the decomposed name through the line %q here: %v", ignore, err)
				}
				if primed {
					PrimeLinkedReads([]string{link})
				}
				if err := CheckLinkedRead(link, project); err != nil {
					t.Errorf("a link Git ignores and does not track must load: %v", err)
				}
			})
		}
	}
}
