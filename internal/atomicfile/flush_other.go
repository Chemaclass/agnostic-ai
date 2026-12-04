//go:build !darwin && !linux

package atomicfile

// Flush does nothing here: only macOS and Linux have a flush wired up
// that saves many files without a drive flush for each.
func Flush([]string) error { return nil }

// FlushName does nothing here, as Flush.
func FlushName(string) error { return nil }
