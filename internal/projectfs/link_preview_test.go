package projectfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// previewCopyOf is a folder with no .git standing for project, as a
// preview copy does, holding the file at rel as a plain copy of what it
// reads, as the copy holds a link into a folder it leaves out.
func previewCopyOf(t *testing.T, project, rel string) (copyRoot, file string) {
	t.Helper()
	copyRoot = t.TempDir()
	file = filepath.Join(copyRoot, filepath.FromSlash(rel))
	data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(CheckLinksInOriginals(map[string]string{copyRoot: project}))
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return copyRoot, file
}

// A read in a preview copy is checked at the file it stands for, and
// the refusal names the project's file as the real run does (#4591).
func TestCheckLinkedRead_ChecksAPreviewCopyAtItsOriginal(t *testing.T) {
	for _, target := range []string{".env", "private/notes.md"} {
		t.Run(target, func(t *testing.T) {
			project := ignoredLinkProject(t)
			link := filepath.Join(project, ".agnostic-ai", "env.md")
			testutil.SymlinkOrSkip(t, relPath(t, filepath.Dir(link), filepath.Join(project, filepath.FromSlash(target))), link)
			copyRoot, file := previewCopyOf(t, project, ".agnostic-ai/env.md")
			if !ReadsAsLink(file) {
				t.Fatal("the copy of a link does not read as a link")
			}

			err := CheckLinkedRead(file, copyRoot)

			if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want a refusal saying Git ignores the target, got %v", err)
			}
			if strings.Contains(err.Error(), copyRoot) || !strings.Contains(err.Error(), filepath.Join(project, filepath.FromSlash(target))) {
				t.Errorf("the refusal does not name the project's files: %v", err)
			}
		})
	}
}

// Copies can nest, as the copy of a source folder inside the project's
// copy, and the innermost names the file.
func TestCheckLinkedRead_MapsANestedPreviewCopyToItsOwnOriginal(t *testing.T) {
	project := ignoredLinkProject(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "rule.md"), []byte("Rule.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	copyRoot := t.TempDir()
	nested := filepath.Join(copyRoot, "nested")
	// A map has no order, so the copies are set up a few times over.
	for range 20 {
		restore := CheckLinksInOriginals(map[string]string{copyRoot: project, nested: source})
		got, ok := originalOf(filepath.Join(nested, "rule.md"))
		restore()
		if !ok || got != filepath.Join(source, "rule.md") {
			t.Fatalf("the nested copy maps to %q, %v", got, ok)
		}
	}
}

// A file the preview wrote has no original, so the copy alone decides.
func TestCheckLinkedRead_ChecksAFileOnlyThePreviewCopyHoldsThere(t *testing.T) {
	project := ignoredLinkProject(t)
	copyRoot, _ := previewCopyOf(t, project, "docs/notes.md")
	file := filepath.Join(copyRoot, ".agnostic-ai", "new.md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("New.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadsAsLink(file) {
		t.Error("a file only the copy holds reads as a link")
	}
	if err := CheckLinkedRead(file, copyRoot); err != nil {
		t.Errorf("a file only the copy holds is refused: %v", err)
	}
}

// An `@path` line in a preview copy names a file Git ignores in the
// project, which the copy may leave out (#4591).
func TestCheckIgnoredInclude_ChecksAPreviewCopyAtItsOriginal(t *testing.T) {
	project := ignoredLinkProject(t)
	copyRoot, _ := previewCopyOf(t, project, "docs/notes.md")

	err := CheckIgnoredInclude(filepath.Join(copyRoot, "private", "notes.md"))

	if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want a refusal saying Git ignores the file, got %v", err)
	}
	if err := CheckIgnoredInclude(filepath.Join(copyRoot, "docs", "notes.md")); err != nil {
		t.Errorf("a tracked file is refused: %v", err)
	}
}

func relPath(t *testing.T, from, to string) string {
	t.Helper()
	rel, err := filepath.Rel(from, to)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}
