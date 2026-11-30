package cli

import (
	"io"
	"sync"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

// swapWarner sends capability warnings to w until the returned function
// puts back the writer that was there before. Restoring the earlier
// writer, not os.Stderr, keeps --quiet in force once a helper that
// silenced warnings for its own render returns.
func swapWarner(w io.Writer) (restore func()) {
	prev := adapters.Warner()
	adapters.SetWarner(w)
	return func() { adapters.SetWarner(prev) }
}

// quietWriter drops warnings. --quiet installs the one quietWarner, of
// its own type, so a later run can tell the writer --quiet left from an
// io.Discard or a buffer a caller set on purpose.
type quietWriter struct{}

func (*quietWriter) Write(p []byte) (int, error) { return len(p), nil }

var (
	quietWarner io.Writer = &quietWriter{}
	// quietMu guards quietReplaced and the check and swap around it.
	quietMu sync.Mutex
	// quietReplaced is the writer the first -q run replaced.
	quietReplaced io.Writer
)

// applyQuietWarner sets warnings for a run that starts. Under -q it
// silences them and records the writer it replaced, unless warnings are
// already silenced by an earlier -q. Without -q it puts that writer back
// when the writer -q installed is still there, since a -q run earlier in
// the process, as serve and the tests run them, leaves it in place. Any
// other writer stays.
func applyQuietWarner(quiet bool) {
	quietMu.Lock()
	defer quietMu.Unlock()
	current := adapters.Warner()
	switch {
	case quiet && current != quietWarner:
		quietReplaced = current
		adapters.SetWarner(quietWarner)
	case !quiet && current == quietWarner && quietReplaced != nil:
		// quietReplaced stays: serve puts the quiet writer back after
		// each sync it runs in process, and the next sync without -q
		// needs it again.
		adapters.SetWarner(quietReplaced)
	}
}
