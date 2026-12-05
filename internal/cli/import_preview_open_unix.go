//go:build unix

package cli

import (
	"os"

	"golang.org/x/sys/unix"
)

// previewReadFlags opens a file for the preview copy without waiting: a
// pipe opens at once instead of waiting for a writer, and a terminal does
// not become the controlling one.
const previewReadFlags = os.O_RDONLY | unix.O_NONBLOCK | unix.O_NOCTTY
