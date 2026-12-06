package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
)

// previewCopies holds the preview copies whose link checks also run on
// the folders they copy (see CheckLinksInOriginals).
var previewCopies struct {
	mu    sync.RWMutex
	pairs []previewCopy
}

// previewCopy is the root of a preview copy and the folder it copies.
type previewCopy struct{ copy, original string }

// CheckLinksInOriginals makes the read checks on a file in a preview
// copy check the same file in the folder it copies first, until the
// returned func runs. copies maps each copy root to that folder. A
// preview copy has no .git, so Git ignores nothing there, and it holds
// a plain file where a link leads into a folder the copy leaves out, so
// a link the real run refuses would pass in the copy. A refusal there
// names the file and its target as the real run does. A file the copy
// holds and the folder does not, such as one the preview wrote, is
// checked in the copy only. One preview at a time.
func CheckLinksInOriginals(copies map[string]string) (restore func()) {
	var pairs []previewCopy
	for root, original := range copies {
		root, original = filepath.Clean(root), filepath.Clean(original)
		pairs = append(pairs, previewCopy{copy: root, original: original})
		if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
			pairs = append(pairs, previewCopy{copy: real, original: original})
		}
	}
	previewCopies.mu.Lock()
	previewCopies.pairs = pairs
	previewCopies.mu.Unlock()
	return func() {
		previewCopies.mu.Lock()
		previewCopies.pairs = nil
		previewCopies.mu.Unlock()
	}
}

// originalOf returns the path abs, an absolute path in a preview copy,
// stands for in the folder that copy copies. Copies can nest, as the
// copy of a source folder inside the project, so the innermost wins.
func originalOf(abs string) (string, bool) {
	previewCopies.mu.RLock()
	defer previewCopies.mu.RUnlock()
	best, original := "", ""
	for _, p := range previewCopies.pairs {
		rel, err := filepath.Rel(p.copy, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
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
func checkOriginalRead(path, original string, roots []string) error {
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
			if o, ok := originalOf(abs); ok {
				mapped[i] = o
			}
		}
	}
	_, err := linkedReadTargetAt(name, original, mapped)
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
func checkOriginalWrite(name, root, original, verb string, parentsOnly, bookkeeping bool) error {
	projectRoot, ok := originalOf(root)
	if !ok {
		return nil
	}
	err := checkProjectLinksAs(name, projectRoot, original, verb, parentsOnly, bookkeeping)
	if _, refused := errors.AsType[*LinkRefusal](err); refused {
		return err
	}
	return nil
}

// CheckLinkedReadAs is CheckLinkedRead for path, named name in a
// refusal, for a preview that checks a file of the project itself under
// the name the run in its copy reads it by.
func CheckLinkedReadAs(name, path string, roots ...string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	_, err = linkedReadTargetAt(name, abs, roots)
	return err
}

// checkOriginalInclude is CheckIgnoredInclude for original, the file
// path in a preview copy stands for. It returns only a refusal.
func checkOriginalInclude(path, original string) error {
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
	err = checkIgnoredFile(path, real)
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
	if IsLink(path) {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	original, ok := originalOf(abs)
	return ok && IsLink(original)
}

// PreviewPath returns the path that path, in a preview copy, stands for
// in the folder the copy copies, whether or not it exists there. ok is
// false outside a preview copy.
func PreviewPath(path string) (original string, ok bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	return originalOf(abs)
}

// PreviewOriginal returns the file path, in a preview copy, stands for in
// the folder the copy copies, when that file exists there, for a reader
// whose own check must ask the file the real run reads (see
// CheckLinksInOriginals). ok is false outside a preview copy.
func PreviewOriginal(path string) (original string, ok bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	original, ok = originalOf(abs)
	if !ok {
		return "", false
	}
	if _, err := os.Lstat(original); err != nil {
		return "", false
	}
	return original, true
}

// copyOf returns the path in a preview copy that abs, an absolute path in
// the folder the copy copies, stands for: originalOf turned around.
func copyOf(abs string) (string, bool) {
	previewCopies.mu.RLock()
	defer previewCopies.mu.RUnlock()
	spellings := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		spellings = append(spellings, real)
	}
	best, copied := "", ""
	for _, p := range previewCopies.pairs {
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

// outputsIntoPreviewCopy points each absolute output path of a config
// loaded in a preview copy that names a place in the project at the same
// place in the copy, so the preview writes where the real run writes.
func (c *Config) outputsIntoPreviewCopy(root string) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return
	}
	if _, ok := originalOf(abs); !ok {
		return
	}
	for name, o := range c.Outputs {
		for _, f := range reflect.ValueOf(&o).Elem().Fields() {
			if f.Kind() != reflect.String || !filepath.IsAbs(f.String()) {
				continue
			}
			if copied, ok := copyOf(f.String()); ok {
				f.SetString(copied)
			}
		}
		c.Outputs[name] = o
	}
}
