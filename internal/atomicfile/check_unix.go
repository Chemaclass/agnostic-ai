//go:build unix

package atomicfile

import "golang.org/x/sys/unix"

// writable reports why the process cannot create an entry in dir.
func writable(dir string) error {
	return unix.Access(dir, unix.W_OK|unix.X_OK)
}
