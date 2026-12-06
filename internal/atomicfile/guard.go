package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

var guard struct {
	mu   sync.Mutex
	root string
}

// GuardWritesOutside makes every write of this package, and every change
// a caller checks with CheckGuarded, fail when it lands outside root once
// links are followed, until restore runs. A preview that runs the real
// command in a temporary copy sets it with the copy's temporary folder,
// so a link the copy holds to a real folder never takes a write out.
func GuardWritesOutside(root string) (restore func()) {
	if abs, err := filepath.Abs(root); err == nil {
		root = ResolveExisting(abs)
	}
	guard.mu.Lock()
	prev := guard.root
	guard.root = root
	guard.mu.Unlock()
	return func() {
		guard.mu.Lock()
		guard.root = prev
		guard.mu.Unlock()
	}
}

// GuardedRoot returns the root GuardWritesOutside holds, empty when none.
func GuardedRoot() string {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	return guard.root
}

// CheckGuarded refuses a change at path that lands outside the root
// GuardWritesOutside holds. follow tells whether the change follows a
// link at path, as a write does, or changes the entry itself, as a
// remove, a chmod of a link or a new link does.
func CheckGuarded(path string, follow bool) error {
	root := GuardedRoot()
	if root == "" {
		return nil
	}
	if target, outside := LeadsOutside(root, path, follow); outside {
		return fmt.Errorf("refusing to write %s: it leads to %s, outside the preview copy %s", path, target, root)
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
	if err := CheckGuarded(dir, true); err != nil {
		return err
	}
	return os.MkdirAll(dir, perm)
}

// Remove is os.Remove that CheckGuarded allows first. A link at path is
// removed, not followed.
func Remove(path string) error {
	if err := CheckGuarded(path, false); err != nil {
		return err
	}
	return os.Remove(path)
}

// RemoveAll is os.RemoveAll that CheckGuarded allows first.
func RemoveAll(path string) error {
	if err := CheckGuarded(path, false); err != nil {
		return err
	}
	return os.RemoveAll(path)
}
