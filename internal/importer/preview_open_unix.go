//go:build unix

package importer

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// previewReadFlags opens a file for the preview copy without waiting: a
// pipe opens at once instead of waiting for a writer, and a terminal does
// not become the controlling one.
const previewReadFlags = os.O_RDONLY | unix.O_NONBLOCK | unix.O_NOCTTY

// makePreviewPipe puts a pipe in the copy where the project holds a pipe,
// socket or device, so the import the preview runs stops on it as the
// real one does. No one writes to it, and the import opens it without
// waiting.
func makePreviewPipe(target string) error {
	if err := unix.Mkfifo(target, 0o600); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	return nil
}
