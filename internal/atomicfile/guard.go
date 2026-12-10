package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// A Writer can restrict file mutations to one directory. Its zero value
// uses the ordinary file operations without a preview boundary.
type Writer struct {
	root string
}

// NewWriter restricts mutations to root and the paths it contains.
func NewWriter(root string) Writer {
	if abs, err := filepath.Abs(root); err == nil {
		root = ResolveExisting(abs)
	}
	return Writer{root: root}
}

// CheckGuarded refuses a change at path that lands outside the writer's
// root. follow tells whether to resolve a link at path or change that
// directory entry itself.
func (w Writer) CheckGuarded(path string, follow bool) error {
	if w.root == "" {
		return nil
	}
	if target, outside := LeadsOutside(w.root, path, follow); outside {
		return fmt.Errorf("refusing to write %s: it leads to %s, outside the preview copy %s", path, target, w.root)
	}
	return nil
}

// LeadsOutside resolves path as a write resolves it and reports where it
// lands and whether that lies outside root. A path it cannot resolve
// counts as outside.
func LeadsOutside(root, path string, follow bool) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil || root == "" {
		return path, true
	}
	target := filepath.Join(ResolveExisting(filepath.Dir(abs)), filepath.Base(abs))
	if follow {
		if t, err := Target(target); err == nil {
			target = ResolveExisting(t)
		} else {
			target = ResolveExisting(target)
		}
	}
	rel, err := filepath.Rel(root, target)
	return target, err != nil || !filepath.IsLocal(rel)
}

// ResolveExisting resolves the links of the longest part of path that
// exists and keeps the rest as written. A broken link is followed to its
// missing end, which a write creates.
func ResolveExisting(path string) string {
	return resolveExistingHops(path, maxLinkHops)
}

func resolveExistingHops(path string, hops int) string {
	rest := ""
	for p := path; ; p = filepath.Dir(p) {
		real, err := filepath.EvalSymlinks(p)
		if err == nil {
			return filepath.Join(real, rest)
		}
		if info, lerr := os.Lstat(p); lerr == nil {
			if link, rerr := os.Readlink(p); info.Mode()&fs.ModeSymlink != 0 && rerr == nil && hops > 0 {
				if !filepath.IsAbs(link) {
					// The folder resolves before a `..` in the link applies.
					link = filepath.Join(resolveExistingHops(filepath.Dir(p), hops-1), link)
				}
				return filepath.Join(resolveExistingHops(link, hops-1), rest)
			}
			return filepath.Join(p, rest)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(p, rest)
		}
		if filepath.Dir(p) == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

// MkdirAll is os.MkdirAll that CheckGuarded allows first.
func MkdirAll(dir string, perm fs.FileMode) error {
	return (Writer{}).MkdirAll(dir, perm)
}

func (w Writer) MkdirAll(dir string, perm fs.FileMode) error {
	if err := w.CheckGuarded(dir, true); err != nil {
		return err
	}
	return os.MkdirAll(dir, perm)
}

// Remove is os.Remove that CheckGuarded allows first. A link at path is
// removed, not followed.
func Remove(path string) error {
	return (Writer{}).Remove(path)
}

func (w Writer) Remove(path string) error {
	if err := w.CheckGuarded(path, false); err != nil {
		return err
	}
	return os.Remove(path)
}

// RemoveAll is os.RemoveAll that CheckGuarded allows first.
func RemoveAll(path string) error {
	return (Writer{}).RemoveAll(path)
}

func (w Writer) RemoveAll(path string) error {
	if err := w.CheckGuarded(path, false); err != nil {
		return err
	}
	return os.RemoveAll(path)
}
