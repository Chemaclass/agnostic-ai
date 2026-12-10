//go:build !windows

package terminal

// startInNewConsole has no console to open outside Windows.
func startInNewConsole(string, ...string) error { return ErrNotHere }
