package emit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
)

var outsideWrites struct {
	mu      sync.Mutex
	skip    bool
	root    string
	skipped []SkippedWrite
}

// SkippedWrite is a write outside the working folder that a pass made
// under SkipWritesOutsideProject left alone: the line Pattern added to
// the info/exclude at Path, a seed of the memory store at Path, or else
// Path itself, created or changed.
type SkippedWrite struct {
	Path, Pattern string
	Seed          *MemorySeed
}

// SkipWritesOutsideProject makes the writers that change a file outside
// the working folder, such as info/exclude, the repo memory store and the
// shared handoff store, do nothing until restore runs. A preview that
// runs the real sync in a copy of the project sets it, and plans those
// writes instead.
// Any other write of the pass that leads outside the working folder is
// refused (RefuseWriteOutsideCopy), so a new writer fails the preview
// instead of changing the user's files.
func SkipWritesOutsideProject() (restore func()) {
	root, err := filepath.Abs(".")
	if err == nil {
		root = resolveExisting(root)
	}
	outsideWrites.mu.Lock()
	prev, prevRoot := outsideWrites.skip, outsideWrites.root
	outsideWrites.skip, outsideWrites.root, outsideWrites.skipped = true, root, nil
	outsideWrites.mu.Unlock()
	return func() {
		outsideWrites.mu.Lock()
		outsideWrites.skip, outsideWrites.root = prev, prevRoot
		outsideWrites.mu.Unlock()
	}
}

func skipRoot() (string, bool) {
	outsideWrites.mu.Lock()
	defer outsideWrites.mu.Unlock()
	return outsideWrites.root, outsideWrites.skip
}

// SkipsWriteOutside reports whether a write to path is skipped: writes
// outside the working folder are skipped, and path lies outside it.
func SkipsWriteOutside(path string) bool {
	root, skip := skipRoot()
	if !skip {
		return false
	}
	_, outside := leadsOutside(root, path, true)
	return outside
}

// RefuseWriteOutsideCopy refuses a write to path, following a link at
// path as a write does, that lands outside the working folder while
// SkipWritesOutsideProject holds.
func RefuseWriteOutsideCopy(path string) error {
	return refuseOutsideCopy(path, true)
}

// RefuseRemoveOutsideCopy is RefuseWriteOutsideCopy for a change to the
// entry at path itself, such as removing it or creating a link there:
// a link at path is not followed.
func RefuseRemoveOutsideCopy(path string) error {
	return refuseOutsideCopy(path, false)
}

func refuseOutsideCopy(path string, follow bool) error {
	root, skip := skipRoot()
	if !skip {
		return nil
	}
	if target, outside := leadsOutside(root, path, follow); outside {
		return fmt.Errorf("refusing to write %s: it leads to %s, outside the preview copy %s", path, target, root)
	}
	return nil
}

// leadsOutside resolves path as a write resolves it and reports whether
// the result lies outside root. A path it cannot resolve counts as
// outside.
func leadsOutside(root, path string, follow bool) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil || root == "" {
		return path, true
	}
	target := filepath.Join(resolveExisting(filepath.Dir(abs)), filepath.Base(abs))
	if follow {
		if t, err := atomicfile.Target(target); err == nil {
			target = resolveExisting(t)
		} else {
			target = resolveExisting(target)
		}
	}
	rel, err := filepath.Rel(root, target)
	return target, err != nil || !filepath.IsLocal(rel)
}

// resolveExisting resolves the links of the longest part of path that
// exists and keeps the rest as written. A broken link is followed to its
// missing end, which a write creates.
func resolveExisting(path string) string {
	return resolveExistingHops(path, 40)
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

// NoteSkippedWrite records a write SkipWritesOutsideProject left alone.
func NoteSkippedWrite(w SkippedWrite) {
	outsideWrites.mu.Lock()
	defer outsideWrites.mu.Unlock()
	outsideWrites.skipped = append(outsideWrites.skipped, w)
}

// TakeSkippedWrites returns the writes left alone since the last call, in
// the order found, and forgets them.
func TakeSkippedWrites() []SkippedWrite {
	outsideWrites.mu.Lock()
	defer outsideWrites.mu.Unlock()
	skipped := outsideWrites.skipped
	outsideWrites.skipped = nil
	return skipped
}
