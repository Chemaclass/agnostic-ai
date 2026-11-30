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
