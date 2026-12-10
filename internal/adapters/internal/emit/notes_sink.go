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

var legacyNotes Notes

func DefaultNotes() *Notes { return &legacyNotes }

var (
	capabilityWarnState = &legacyNotes.warnings
	coverageNoteState   = &legacyNotes.coverage
)

// DiscardNotes is used by predictions whose diagnostics are unneeded.
var DiscardNotes = &Notes{discard: true}

func FirstNotes(collectors []*Notes) *Notes {
	if len(collectors) > 0 {
		return collectors[0]
	}
	return nil
}

func NewNotes(w io.Writer) *Notes {
	if w == nil {
		w = os.Stderr
	}
	return &Notes{writer: w}
}

func (n *Notes) buffer() *Notes {
	if n == nil {
		return &legacyNotes
	}
	return n
}

func (n *Notes) warner() io.Writer {
	if n == nil || n == &legacyNotes {
		return Warner()
	}
	if n.discard {
		return io.Discard
	}
	if n.writer == nil {
		return os.Stderr
	}
	return n.writer
}

func (n *Notes) Warnf(format string, args ...any) {
	buffer := n.buffer()
	buffer.writeMu.Lock()
	defer buffer.writeMu.Unlock()
	_, _ = fmt.Fprintf(n.warner(), format, args...)
}

func (n *Notes) skipsCoverage() bool { return n != nil && n.discard }

// Records reports whether n keeps what it is handed.
func (n *Notes) Records() bool { return n == nil || !n.discard }

func (s *Session) NotesForPath(path string) *Notes {
	if s.IsUnmanaged(path) {
		return DiscardNotes
	}
	return s.Notes()
}
