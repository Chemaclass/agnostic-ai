//go:build unix

package cli

import "golang.org/x/sys/unix"

// canCreateIn reports whether the process may add an entry to dir.
func canCreateIn(dir string) bool {
	return unix.Access(dir, unix.W_OK|unix.X_OK) == nil
}
