package emit

import (
	"fmt"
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
	return RefuseWriteOutsideCopyWithWriter(path, atomicfile.Writer{})
}

func RefuseWriteOutsideCopyWithWriter(path string, writer atomicfile.Writer) error {
	return refuseOutsideCopy(path, true, writer)
}

func (s *Session) refuseWriteOutsideCopy(path string) error {
	return RefuseWriteOutsideCopyWithWriter(path, s.ProjectFileAccess().Writer)
}

// RefuseRemoveOutsideCopy is RefuseWriteOutsideCopy for a change to the
// entry at path itself, such as removing it or creating a link there:
// a link at path is not followed.
func RefuseRemoveOutsideCopy(path string) error {
	return RefuseRemoveOutsideCopyWithWriter(path, atomicfile.Writer{})
}

func RefuseRemoveOutsideCopyWithWriter(path string, writer atomicfile.Writer) error {
	return refuseOutsideCopy(path, false, writer)
}

func (s *Session) refuseRemoveOutsideCopy(path string) error {
	return RefuseRemoveOutsideCopyWithWriter(path, s.ProjectFileAccess().Writer)
}

func refuseOutsideCopy(path string, follow bool, writer atomicfile.Writer) error {
	if err := writer.CheckGuarded(path, follow); err != nil {
		return err
	}
	root, skip := skipRoot()
	if !skip {
		return nil
	}
	if target, outside := leadsOutside(root, path, follow); outside {
		return fmt.Errorf("refusing to write %s: it leads to %s, outside the preview copy %s", path, target, root)
	}
	return nil
}

func leadsOutside(root, path string, follow bool) (string, bool) {
	return atomicfile.LeadsOutside(root, path, follow)
}

func resolveExisting(path string) string { return atomicfile.ResolveExisting(path) }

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
