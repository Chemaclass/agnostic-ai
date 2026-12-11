//go:build !windows

package importtest

import (
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// MakeSpecialFile makes a named pipe or a socket at path.
func MakeSpecialFile(t *testing.T, path, kind string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "pipe":
		if err := syscall.Mkfifo(path, 0o644); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
	case "socket":
		// Bound by its base name: a socket path has a short length limit.
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		testutil.Chdir(t, filepath.Dir(path))
		l, err := net.Listen("unix", filepath.Base(path))
		if err != nil {
			t.Skipf("listen unix: %v", err)
		}
		l.(*net.UnixListener).SetUnlinkOnClose(false)
		_ = l.Close()
		testutil.Chdir(t, wd)
	default:
		t.Fatalf("unknown kind %q", kind)
	}
}

// ReleasePipesAfter opens each pipe below roots for writing, again and
// again, once d has passed, so a reader blocked on one gets an end of
// file and the test fails instead of hanging. The returned func stops
// it and reports whether it had to release a reader.
func ReleasePipesAfter(d time.Duration, roots ...string) func() bool {
	var mu sync.Mutex
	stopped, fired := false, false
	stop := make(chan struct{})
	timer := time.AfterFunc(d, func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			for _, root := range roots {
				_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
					if err == nil && e.Type()&os.ModeNamedPipe != 0 {
						if f, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
							mu.Lock()
							fired = true
							mu.Unlock()
							_ = f.Close()
						}
					}
					return nil
				})
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	return func() bool {
		timer.Stop()
		mu.Lock()
		defer mu.Unlock()
		if !stopped {
			stopped = true
			close(stop)
		}
		return fired
	}
}
