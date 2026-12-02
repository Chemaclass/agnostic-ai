//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris || windows

package filelock

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLock_WaitsForAnotherOpenFileToClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.lock")
	holder, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	releaseHolder, err := Lock(holder)
	if err != nil {
		t.Fatal(err)
	}
	waiter, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = waiter.Close() })

	type acquisition struct {
		release func()
		err     error
	}
	started := make(chan struct{})
	done := make(chan acquisition, 1)
	go func() {
		close(started)
		release, err := Lock(waiter)
		done <- acquisition{release, err}
	}()
	<-started
	select {
	case got := <-done:
		if got.release != nil {
			got.release()
		}
		t.Fatalf("the lock call completed while the holder was open: %v", got.err)
	case <-time.After(50 * time.Millisecond):
	}
	releaseHolder()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		got.release()
		if _, err := waiter.Stat(); err == nil {
			t.Error("stat succeeded after the release closed the file")
		}
	case <-time.After(5 * time.Second):
		t.Error("the waiter did not acquire the lock after the holder closed it")
	}
}
