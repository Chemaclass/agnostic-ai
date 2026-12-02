//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package filelock

import (
	"os"

	"golang.org/x/sys/unix"
)

// Lock waits for an exclusive lock. On success, release closes the file.
// The caller closes the file on failure.
func Lock(file *os.File) (release func(), err error) {
	return flock(file, unix.LOCK_EX)
}

func flock(file *os.File, flags int) (func(), error) {
	if err := unix.Flock(int(file.Fd()), flags); err != nil {
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}
