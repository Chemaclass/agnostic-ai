//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd && !solaris && !windows

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLock_LeavesTheFileOpenWhenNativeBlockingIsUnavailable(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "cache.lock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })

	if release, err := Lock(file); release != nil || !errors.Is(err, ErrBlockingUnsupported) {
		t.Errorf("lock error = %v, want the native lock error without a release", err)
	}
	if _, err := file.Stat(); err != nil {
		t.Errorf("the caller still owns the file after failure: %v", err)
	}
}
