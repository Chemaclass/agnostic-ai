//go:build !darwin && !linux && !windows

package atomicfile

// Flush does nothing here: only macOS, Linux and Windows have a flush
// wired up.
func Flush([]string) error { return nil }

// FlushName does nothing here, as Flush.
func FlushName(string) error { return nil }
