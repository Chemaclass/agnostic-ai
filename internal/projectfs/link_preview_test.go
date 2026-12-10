package projectfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// previewCopyOf is a folder with no .git standing for project, as a
// preview copy does, holding the file at rel as a plain copy of what it
// reads, as the copy holds a link into a folder it leaves out.
func previewCopyOf(t *testing.T, project, rel string) (access Access, copyRoot, file string) {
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
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)
	return (Access{}).WithPreviewCopies(map[string]string{copyRoot: project}), copyRoot, file
}

// A read in a preview copy is checked at the file it stands for, and
// the refusal names the project's file as the real run does (#4591).
func TestCheckLinkedRead_ChecksAPreviewCopyAtItsOriginal(t *testing.T) {
	for _, target := range []string{".env", "private/notes.md"} {
		t.Run(target, func(t *testing.T) {
			project := ignoredLinkProject(t)
			link := filepath.Join(project, ".agnostic-ai", "env.md")
			testutil.SymlinkOrSkip(t, relPath(t, filepath.Dir(link), filepath.Join(project, filepath.FromSlash(target))), link)
			access, copyRoot, file := previewCopyOf(t, project, ".agnostic-ai/env.md")
			if !access.ReadsAsLink(file) {
				t.Fatal("the copy of a link does not read as a link")
			}

			err := access.CheckLinkedRead(file, copyRoot)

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
		access := (Access{}).WithPreviewCopies(map[string]string{copyRoot: project, nested: source})
		got, ok := access.PreviewPath(filepath.Join(nested, "rule.md"))
		if !ok || got != filepath.Join(source, "rule.md") {
			t.Fatalf("the nested copy maps to %q, %v", got, ok)
		}
	}
}

// A file the preview wrote has no original, so the copy alone decides.
func TestCheckLinkedRead_ChecksAFileOnlyThePreviewCopyHoldsThere(t *testing.T) {
	project := ignoredLinkProject(t)
	access, copyRoot, _ := previewCopyOf(t, project, "docs/notes.md")
	file := filepath.Join(copyRoot, ".agnostic-ai", "new.md")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("New.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if access.ReadsAsLink(file) {
		t.Error("a file only the copy holds reads as a link")
	}
	if err := access.CheckLinkedRead(file, copyRoot); err != nil {
		t.Errorf("a file only the copy holds is refused: %v", err)
	}
}

// An `@path` line in a preview copy names a file Git ignores in the
// project, which the copy may leave out (#4591).
func TestCheckIgnoredInclude_ChecksAPreviewCopyAtItsOriginal(t *testing.T) {
	project := ignoredLinkProject(t)
	access, copyRoot, _ := previewCopyOf(t, project, "docs/notes.md")

	err := access.CheckIgnoredInclude(filepath.Join(copyRoot, "private", "notes.md"))

	if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want a refusal saying Git ignores the file, got %v", err)
	}
	if err := access.CheckIgnoredInclude(filepath.Join(copyRoot, "docs", "notes.md")); err != nil {
		t.Errorf("a tracked file is refused: %v", err)
	}
}

func TestPreviewCopies_KeepsIndependentMappings(t *testing.T) {
	firstCopy, firstOriginal := t.TempDir(), t.TempDir()
	secondCopy, secondOriginal := t.TempDir(), t.TempDir()
	firstPaths := map[string]string{firstCopy: firstOriginal}
	first := (Access{}).WithPreviewCopies(firstPaths)
	second := first.WithPreviewCopies(map[string]string{secondCopy: secondOriginal})
	firstPaths[firstCopy] = secondOriginal

	t.Run("first preview", func(t *testing.T) {
		t.Parallel()
		checkPreviewPaths(t, first, firstCopy, firstOriginal, secondCopy)
	})
	t.Run("second preview", func(t *testing.T) {
		t.Parallel()
		checkPreviewPaths(t, second, secondCopy, secondOriginal, firstCopy)
	})
	if path, ok := (Access{}).PreviewPath(firstCopy); ok {
		t.Errorf("ordinary access maps the first copy to %q", path)
	}
}

func TestPreviewWriteScope_KeepsIndependentRootsAndMarkers(t *testing.T) {
	firstRoot, secondRoot := t.TempDir(), t.TempDir()
	firstSource, secondSource := t.TempDir(), t.TempDir()
	firstMarker := filepath.Join("tools", "first")
	secondMarker := filepath.Join("tools", "second")
	sourceRoots := []string{firstSource}
	outside := map[string]bool{firstMarker: true}
	first := (Access{}).
		WithPreviewSourceCopies([]PreviewSourceCopy{{Original: firstRoot, Shadow: firstSource}}).
		WithPreviewWriteScope(firstRoot, sourceRoots, outside)
	second := first.
		WithPreviewWriteScope(secondRoot, []string{secondSource}, map[string]bool{secondMarker: true}).
		WithPreviewSourceCopies([]PreviewSourceCopy{{Original: secondRoot, Shadow: secondSource}})
	sourceRoots[0] = secondSource
	outside[firstMarker] = false

	t.Run("first preview", func(t *testing.T) {
		t.Parallel()
		checkPreviewWriteScope(t, first, firstRoot, firstSource, firstMarker, secondMarker, secondRoot, secondSource)
		if first.PreviewSourceCopyCount() != 1 || first.PreviewSourceCopyAt(0).Shadow != firstSource {
			t.Error("first preview lost its source copies")
		}
	})
	t.Run("second preview", func(t *testing.T) {
		t.Parallel()
		checkPreviewWriteScope(t, second, secondRoot, secondSource, secondMarker, firstMarker, firstRoot, firstSource)
		if second.PreviewSourceCopyCount() != 1 || second.PreviewSourceCopyAt(0).Shadow != secondSource {
			t.Error("second preview lost its source copies")
		}
	})
	ordinary := Access{}
	if ordinary.IsPreview() || !ordinary.AllowsPreviewWrite(firstRoot) || ordinary.CopiedFromOutside(firstMarker) {
		t.Error("ordinary file access has preview policy")
	}
	readOnly := first.WithPreviewWriteScope("", nil, nil)
	if readOnly.IsPreview() || !readOnly.AllowsPreviewWrite(secondRoot) || readOnly.CopiedFromOutside(firstMarker) || readOnly.PreviewSourceCopyCount() != 1 {
		t.Error("clearing the write scope changed the source copies")
	}
}

func checkPreviewWriteScope(t *testing.T, access Access, root, source, marker, otherMarker string, otherRoots ...string) {
	t.Helper()
	if !access.IsPreview() {
		t.Error("preview policy missing")
	}
	for _, path := range []string{root, filepath.Join(root, "rules", "rule.md"), filepath.Join(source, "source.md")} {
		if !access.AllowsPreviewWrite(path) {
			t.Errorf("preview refused its own path %q", path)
		}
	}
	for _, path := range otherRoots {
		if access.AllowsPreviewWrite(filepath.Join(path, "other.md")) {
			t.Errorf("preview allowed another scope's path under %q", path)
		}
	}
	if !access.CopiedFromOutside(marker) || access.CopiedFromOutside(filepath.Join(marker, "child")) || access.CopiedFromOutside(otherMarker) {
		t.Errorf("preview outside-link markers do not identify only %q", marker)
	}
}

func TestPreviewWriteScope_ReadMappingDoesNotPermitAHolderWrite(t *testing.T) {
	root := t.TempDir()
	copyRoot, holder := filepath.Join(root, "project"), filepath.Join(root, "held")
	original := t.TempDir()
	access := (Access{Writer: atomicfile.NewWriter(root)}).
		WithPreviewWriteScope(copyRoot, nil, nil).
		WithPreviewCopies(map[string]string{holder: original})

	path := filepath.Join(holder, "held.md")
	if got, ok := access.PreviewPath(path); !ok || got != filepath.Join(original, "held.md") {
		t.Fatalf("preview read path = %q, %v", got, ok)
	}
	if err := access.Writer.CheckGuarded(path, true); err != nil {
		t.Fatalf("expected holder inside the writer boundary: %v", err)
	}
	if access.AllowsPreviewWrite(path) {
		t.Errorf("preview allows direct write to read-only holder %q", path)
	}
}

func checkPreviewPaths(t *testing.T, access Access, copyRoot, original, other string) {
	t.Helper()
	copyPath := filepath.Join(copyRoot, "notes.md")
	originalPath := filepath.Join(original, "notes.md")
	if got, ok := access.PreviewPath(copyPath); !ok || got != originalPath {
		t.Errorf("PreviewPath(%q) = %q, %v, want %q", copyPath, got, ok, originalPath)
	}
	if got, ok := access.PreviewCopy(originalPath); !ok || got != copyPath {
		t.Errorf("PreviewCopy(%q) = %q, %v, want %q", originalPath, got, ok, copyPath)
	}
	if got, ok := access.PreviewPath(filepath.Join(other, "notes.md")); ok {
		t.Errorf("access maps the other preview to %q", got)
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
