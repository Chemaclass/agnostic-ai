package testutil

import (
	"os"
	"testing"
)

// SilenceStreams redirects stdout and stderr until the serial test ends.
func SilenceStreams(t *testing.T) {
	t.Helper()
	stdout, stderr := os.Stdout, os.Stderr
	devnull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	os.Stdout = devnull
	os.Stderr = devnull
	t.Cleanup(func() {
		os.Stdout = stdout
		os.Stderr = stderr
		_ = devnull.Close()
	})
}
