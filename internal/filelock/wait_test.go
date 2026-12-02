package filelock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockUntil_AttemptsOnceWithExpiredDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	holder, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close() }()
	releaseHolder, err := TryLock(holder)
	if err != nil {
		t.Fatal(err)
	}

	waiter, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = waiter.Close() }()
	deadline := time.Now().Add(-time.Second)
	release, err := LockUntil(waiter, deadline, time.Millisecond)
	if release != nil {
		release()
		t.Fatal("acquired a lock held by another file")
	}
	if !HeldElsewhere(err) {
		t.Errorf("error = %v, want the lock contention error", err)
	}

	releaseHolder()
	release, err = LockUntil(waiter, deadline, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if _, err := waiter.Stat(); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("stat after release = %v, want %v", err, fs.ErrClosed)
	}
}
