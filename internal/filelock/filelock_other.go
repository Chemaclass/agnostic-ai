//go:build !darwin && !linux && !windows

package filelock

import (
	"errors"
	"os"
	"sync"
)

// NativeSupported reports whether locks work across processes.
const NativeSupported = false

// heldLocks names the lock files this process holds. These systems,
// such as the browser build, run one process on files nothing else
// shares, so a lock only has to exclude the requests of this process.
var heldLocks = struct {
	sync.Mutex
	names map[string]bool
}{names: map[string]bool{}}

var errLockHeld = errors.New("another request of this process holds the lock")

// TryLock takes the file's lock, or fails at once when another request
// of this process holds it. The release function gives it up and closes
// the file.
func TryLock(file *os.File) (release func(), err error) {
	heldLocks.Lock()
	defer heldLocks.Unlock()
	name := file.Name()
	if heldLocks.names[name] {
		return nil, errLockHeld
	}
	heldLocks.names[name] = true
	return func() {
		heldLocks.Lock()
		delete(heldLocks.names, name)
		heldLocks.Unlock()
		_ = file.Close()
	}, nil
}

// HeldElsewhere reports whether err is TryLock finding the lock taken.
func HeldElsewhere(err error) bool { return errors.Is(err, errLockHeld) }
