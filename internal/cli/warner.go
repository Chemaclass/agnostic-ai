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

// quietWriter drops warnings. Each -q run that silences them installs
// a new one, of its own type, holding the writer it displaced. A later
// run can then tell the writer --quiet left from an io.Discard or a
// buffer a caller set on purpose, and put back the destination that
// particular quiet writer replaced, even after a helper swapped writers
// around it.
type quietWriter struct{ replaced io.Writer }

func (*quietWriter) Write(p []byte) (int, error) { return len(p), nil }

// quietMu makes the check and the swap in applyQuietWarner one step.
var quietMu sync.Mutex

// applyQuietWarner sets warnings for a run that starts. Under -q it
// installs a quiet writer holding the current one, unless a quiet writer
// is already there. Without -q it puts back what the installed quiet
// writer replaced, since a -q run earlier in the process, as serve and
// the tests run them, leaves it in place. Any other writer stays.
func applyQuietWarner(quiet bool) {
	quietMu.Lock()
	defer quietMu.Unlock()
	q, isQuiet := adapters.Warner().(*quietWriter)
	switch {
	case quiet && !isQuiet:
		adapters.SetWarner(&quietWriter{replaced: adapters.Warner()})
	case !quiet && isQuiet:
		adapters.SetWarner(q.replaced)
	}
}
