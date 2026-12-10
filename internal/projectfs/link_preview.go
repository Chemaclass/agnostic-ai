package projectfs

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/filealias"
)

// previewCopy is the root of a preview copy and the folder it copies.
type previewCopy struct{ copy, original string }

type previewMapping struct{ copies []previewCopy }

// PreviewSourceCopy retains the lexical and physical names used by import planning.
type PreviewSourceCopy struct {
	Original string
	Shadow   string
	Physical string
	Project  bool
}

type previewPathScope struct {
	shadow      string
	sourceRoots []string
	outside     map[string]bool
	copies      []PreviewSourceCopy
}

// WithPreviewSourceCopies keeps the copy records in the order the caller supplied.
func (access Access) WithPreviewSourceCopies(copies []PreviewSourceCopy) Access {
	var scope previewPathScope
	if access.previewPaths != nil {
		scope = *access.previewPaths
	}
	scope.copies = slices.Clone(copies)
	return access.withPreviewPathScope(scope)
}

func (access Access) PreviewSourceCopyCount() int {
	if access.previewPaths == nil {
		return 0
	}
	return len(access.previewPaths.copies)
}

func (access Access) PreviewSourceCopyAt(index int) PreviewSourceCopy {
	return access.previewPaths.copies[index]
}

// WithPreviewWriteScope gives a preview the lexical roots it may write in.
// Read mappings can include holders outside those roots.
func (access Access) WithPreviewWriteScope(shadow string, sourceRoots []string, outside map[string]bool) Access {
	scope := previewPathScope{shadow: shadow}
	if access.previewPaths != nil {
		scope.copies = access.previewPaths.copies
	}
	if shadow != "" {
		scope.sourceRoots = slices.Clone(sourceRoots)
		scope.outside = maps.Clone(outside)
	}
	return access.withPreviewPathScope(scope)
}

func (access Access) withPreviewPathScope(scope previewPathScope) Access {
	access.previewPaths = nil
	if scope.shadow != "" || len(scope.copies) != 0 {
		access.previewPaths = &scope
	}
	return access
}

func (access Access) IsPreview() bool {
	return access.previewPaths != nil && access.previewPaths.shadow != ""
}

// AllowsPreviewWrite checks the path as written; Writer checks where it lands.
func (access Access) AllowsPreviewWrite(path string) bool {
	scope := access.previewPaths
	if scope == nil || scope.shadow == "" {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if _, inside := filealias.PathBelow(scope.shadow, abs); inside {
		return true
	}
	return slices.ContainsFunc(scope.sourceRoots, func(root string) bool {
		_, inside := filealias.PathBelow(root, abs)
		return inside
	})
}

// CopiedFromOutside reports whether a relative path was marked when copying an outside link.
func (access Access) CopiedFromOutside(rel string) bool {
	return access.previewPaths != nil && access.previewPaths.outside[rel]
}

// WithPreviewCopies returns access that checks each copy against its original
// first. The map keys are copy roots and the values are their original folders.
func (access Access) WithPreviewCopies(copies map[string]string) Access {
	var pairs []previewCopy
	for root, original := range copies {
		root, original = filepath.Clean(root), filepath.Clean(original)
		pairs = append(pairs, previewCopy{copy: root, original: original})
		if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
			pairs = append(pairs, previewCopy{copy: real, original: original})
		}
	}
	access.preview = nil
	if len(pairs) > 0 {
		access.preview = &previewMapping{copies: pairs}
	}
	return access
}

// originalOf returns the path abs, an absolute path in a preview copy,
// stands for in the folder that copy copies. Copies can nest, as the
// copy of a source folder inside the project, so the innermost wins.
func (access Access) originalOf(abs string) (string, bool) {
	if access.preview == nil {
		return "", false
	}
	best, original := "", ""
	for _, p := range access.preview.copies {
		rel, inside := filealias.PathBelow(p.copy, abs)
		if !inside {
			continue
		}
		if best == "" || len(p.copy) > len(best) {
			best, original = p.copy, filepath.Join(p.original, rel)
		}
	}
	return original, best != ""
}

// checkOriginalRead runs linkedReadTarget's checks on original, the file
// that path, a file in a preview copy, stands for, with each root that
// lies in a copy taken at its original too. It returns only a refusal: the read
// in the copy reports anything else.
func (access Access) checkOriginalRead(path, original string, roots []string) error {
	if _, err := os.Lstat(original); err != nil {
		return nil
	}
	name := path
	if filepath.IsAbs(path) {
		name = original
	}
	mapped := make([]string, len(roots))
	for i, root := range roots {
		mapped[i] = root
		if abs, err := filepath.Abs(root); err == nil {
			if o, ok := access.originalOf(abs); ok {
				mapped[i] = o
			}
		}
	}
	_, err := access.linkedReadTargetAt(name, original, mapped)
	if _, refused := errors.AsType[*LinkRefusal](err); refused {
		return err
	}
	return nil
}

// sameFileAsOriginal returns where abs, a path in a preview copy, lands
// once its links are followed, when that is where original, the path it
// stands for in the project, lands too: the copy holds a folder link no
// run writes through as a link to the folder itself, so a read through
// it reads the file the real run reads, which checkOriginalRead allowed.
func sameFileAsOriginal(abs, original string) (string, bool) {
	real, _, err := resolvePath(abs, "")
	if err != nil {
		return "", false
	}
	want, _, err := resolvePath(original, "")
	if err != nil || real != want {
		return "", false
	}
	return real, true
}

// checkOriginalWrite runs checkProjectLinks on original, the file that a
// write to a file of the preview copy changes in the project, with root
// taken at its original: the copy holds a link out of the project as a
// plain file, so only the project's link shows the write it would refuse.
// It returns only a refusal; the write in the copy reports anything else.
func (access Access) checkOriginalWrite(name, root, original, verb string, parentsOnly, bookkeeping bool) error {
	projectRoot, ok := access.originalOf(root)
	if !ok {
		return nil
	}
	err := access.checkProjectLinksAs(name, projectRoot, original, verb, parentsOnly, bookkeeping)
	if _, refused := errors.AsType[*LinkRefusal](err); refused {
		return err
	}
	return nil
}

// CheckLinkedReadAs is CheckLinkedRead for path, named name in a
// refusal, for a preview that checks a file of the project itself under
// the name the run in its copy reads it by.
func CheckLinkedReadAs(name, path string, roots ...string) error {
	return (Access{}).CheckLinkedReadAs(name, path, roots...)
}

func (access Access) CheckLinkedReadAs(name, path string, roots ...string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	_, err = access.linkedReadTargetAt(name, abs, roots)
	return err
}

// checkOriginalInclude is CheckIgnoredInclude for original, the file
// path in a preview copy stands for. It returns only a refusal.
func (access Access) checkOriginalInclude(path, original string) error {
	real, _, err := resolvePath(original, "")
	if err != nil {
		return nil
	}
	if _, err := os.Lstat(real); err != nil {
		return nil
	}
	if filepath.IsAbs(path) {
		path = original
	}
	err = access.checkIgnoredFile(path, real)
	if _, refused := errors.AsType[*LinkRefusal](err); refused {
		return err
	}
	return nil
}

// ReadsAsLink is IsLink for a reader that checks only links: a file in a
// preview copy counts as a link when the file it stands for is one,
// since the copy holds a plain file where a link leads into a folder
// it leaves out.
func ReadsAsLink(path string) bool {
	return (Access{}).ReadsAsLink(path)
}

func (access Access) ReadsAsLink(path string) bool {
	if IsLink(path) {
		return true
	}
	original, ok := access.PreviewPath(path)
	return ok && IsLink(original)
}

// PreviewPath returns the path that path, in a preview copy, stands for
// in the folder the copy copies, whether or not it exists there. ok is
// false outside a preview copy.
func (access Access) PreviewPath(path string) (original string, ok bool) {
	if access.preview == nil {
		return "", false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	return access.originalOf(abs)
}

// PreviewOriginal returns the file path, in a preview copy, stands for in
// the folder the copy copies, when that file exists there, for a reader
// whose own check must ask the file the real run reads. ok is false
// outside a preview copy.
func (access Access) PreviewOriginal(path string) (original string, ok bool) {
	original, ok = access.PreviewPath(path)
	if !ok {
		return "", false
	}
	if _, err := os.Lstat(original); err != nil {
		return "", false
	}
	return original, true
}

// PreviewCopy returns the path in a preview copy that abs, an absolute path in
// the folder the copy copies, stands for: originalOf turned around.
func (access Access) PreviewCopy(abs string) (string, bool) {
	if access.preview == nil {
		return "", false
	}
	spellings := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		spellings = append(spellings, real)
	}
	best, copied := "", ""
	for _, p := range access.preview.copies {
		originals := []string{p.original}
		if real, err := filepath.EvalSymlinks(p.original); err == nil && real != p.original {
			originals = append(originals, real)
		}
		for _, original := range originals {
			for _, spelling := range spellings {
				rel, err := filepath.Rel(original, spelling)
				if err != nil || !filepath.IsLocal(rel) && rel != "." {
					continue
				}
				if best == "" || len(original) > len(best) {
					best, copied = original, filepath.Join(p.copy, rel)
				}
			}
		}
	}
	return copied, best != ""
}
