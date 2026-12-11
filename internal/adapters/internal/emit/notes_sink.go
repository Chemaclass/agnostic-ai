package emit

import (
	"fmt"
	"io"
	"os"
	"sync"
)

// Notes collects diagnostics for one operation. Its sessions may share it.
type Notes struct {
	writer   io.Writer
	writeMu  sync.Mutex
	warnings warningBuffer
	coverage coverageBuffer
	aliases  aliasBuffer
	discard  bool
}

// DiscardNotes is used by predictions whose diagnostics are unneeded.
var DiscardNotes = &Notes{discard: true}

func NewNotes(w io.Writer) *Notes {
	if w == nil {
		w = os.Stderr
	}
	return &Notes{writer: w}
}

func (n *Notes) warner() io.Writer {
	if !n.Records() {
		return io.Discard
	}
	if n.writer == nil {
		return os.Stderr
	}
	return n.writer
}

func (n *Notes) Warnf(format string, args ...any) {
	if !n.Records() {
		return
	}
	n.writeMu.Lock()
	defer n.writeMu.Unlock()
	_, _ = fmt.Fprintf(n.warner(), format, args...)
}

func (n *Notes) skipsCoverage() bool { return !n.Records() }

// Records reports whether n keeps what it is handed.
func (n *Notes) Records() bool { return n != nil && !n.discard }

func (s *Session) NotesForPath(path string) *Notes {
	if s.IsUnmanaged(path) {
		return DiscardNotes
	}
	return s.Notes()
}
