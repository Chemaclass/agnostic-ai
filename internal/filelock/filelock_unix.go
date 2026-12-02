//go:build darwin || linux

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// NativeSupported reports whether locks work across processes.
const NativeSupported = true

// TryLock takes the file's lock, or fails at once when another
// open file holds it, in this process or another. Closing the file
// gives the lock up.
func TryLock(file *os.File) (release func(), err error) {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}

// HeldElsewhere reports whether err is TryLock finding the lock taken.
func HeldElsewhere(err error) bool {
	return errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN)
}
