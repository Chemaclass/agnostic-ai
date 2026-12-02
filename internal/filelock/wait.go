// Package filelock takes exclusive locks on open files.
package filelock

import (
	"errors"
	"os"
	"time"
)

// ErrBlockingUnsupported means Lock cannot take a native lock on this system.
var ErrBlockingUnsupported = errors.New("locking is unavailable on this platform")

// LockUntil retries contention and checks the deadline after each failed attempt.
// The caller closes the file on failure. On success, the release function closes it.
func LockUntil(file *os.File, deadline time.Time, interval time.Duration) (func(), error) {
	for {
		release, err := TryLock(file)
		if !HeldElsewhere(err) || time.Now().After(deadline) {
			return release, err
		}
		time.Sleep(interval)
	}
}
