package emit

import (
	"path/filepath"
	"sync"
)

var outsideWrites struct {
	mu   sync.Mutex
	skip bool
}

// SkipWritesOutsideProject makes the writers that change a file outside
// the working folder, such as info/exclude, the repo memory store and the
// shared handoff store, do nothing until restore runs. A preview that
// runs the real sync in a copy of the project sets it, and plans those
// writes instead.
func SkipWritesOutsideProject() (restore func()) {
	outsideWrites.mu.Lock()
	prev := outsideWrites.skip
	outsideWrites.skip = true
	outsideWrites.mu.Unlock()
	return func() {
		outsideWrites.mu.Lock()
		outsideWrites.skip = prev
		outsideWrites.mu.Unlock()
	}
}

// SkipsWriteOutside reports whether a write to path is skipped: writes
// outside the working folder are skipped, and path lies outside it.
func SkipsWriteOutside(path string) bool {
	outsideWrites.mu.Lock()
	skip := outsideWrites.skip
	outsideWrites.mu.Unlock()
	if !skip {
		return false
	}
	root, err := filepath.Abs(".")
	if err != nil {
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return true
	}
	for _, p := range []*string{&root, &abs} {
		if real, err := filepath.EvalSymlinks(*p); err == nil {
			*p = real
		}
	}
	rel, err := filepath.Rel(root, abs)
	return err != nil || !filepath.IsLocal(rel)
}
