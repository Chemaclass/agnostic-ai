// Package adaptertest holds the helpers the target adapters' tests share.
package adaptertest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

// SwapNoteWarner sends coverage notes to the returned buffer for the
// length of the test, starting and ending with none recorded.
func SwapNoteWarner(t *testing.T) *strings.Builder {
	t.Helper()
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	return buf
}

// NewNotes returns a notes value of the test's own and the buffer its
// warnings and flushed notes are written to, so the test shares no state.
func NewNotes() (*emit.Notes, *strings.Builder) {
	buf := &strings.Builder{}
	return emit.NewNotes(buf), buf
}

// PathSetContains reports whether any of paths contains needle, read with
// forward slashes.
func PathSetContains(paths []string, needle string) bool {
	needle = filepath.ToSlash(needle)
	for _, p := range paths {
		if strings.Contains(p, needle) {
			return true
		}
	}
	return false
}

// HeadFor returns the first line of data, or its first 120 bytes, for a
// failure message.
func HeadFor(t *testing.T, data []byte) string {
	t.Helper()
	if i := strings.IndexByte(string(data), '\n'); i >= 0 && i < 120 {
		return string(data[:i])
	}
	if len(data) > 120 {
		return string(data[:120]) + "..."
	}
	return string(data)
}

// ReadFile returns the file at path as a string, failing the test when it
// cannot be read.
func ReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// AssertContainsAll reports each of want that got does not contain.
func AssertContainsAll(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in:\n%s", w, got)
		}
	}
}
