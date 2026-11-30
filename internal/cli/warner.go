package cli

import (
	"io"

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

// quietRestore puts back the warning writer --quiet replaced. It is nil
// when no quiet run has the writer silenced.
var quietRestore func()

// silenceWarningsForQuiet sends warnings to io.Discard for a --quiet
// run. endQuietWarnings puts the earlier writer back.
func silenceWarningsForQuiet() {
	if quietRestore == nil {
		quietRestore = swapWarner(io.Discard)
		return
	}
	adapters.SetWarner(io.Discard)
}

// endQuietWarnings puts back the writer a --quiet run replaced: when that
// run ends, and when the next run in the same process is not quiet, so
// one quiet command does not silence the commands after it.
func endQuietWarnings() {
	if quietRestore != nil {
		quietRestore()
		quietRestore = nil
	}
}
