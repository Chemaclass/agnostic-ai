//go:build unix

package spec

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// loadWithin loads root and fails the test when the load waits longer
// than a read of a regular file could. A reader stuck on a pipe is
// released at cleanup, so a regression does not leak a blocked goroutine.
func loadWithin(t *testing.T, layer Layer, pipes ...string) error {
	t.Helper()
	t.Cleanup(func() {
		for _, p := range pipes {
			if f, err := os.OpenFile(p, os.O_RDWR, 0); err == nil {
				_ = f.Close()
			}
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := LoadLayered([]Layer{layer})
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the load waits on a pipe")
		return nil
	}
}

func TestLoad_APipeWhereASpecFileIsReadIsRefusedAndNamed(t *testing.T) {
	for _, kind := range specFileKinds {
		t.Run(kind.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, ".agnostic-ai", filepath.FromSlash(kind.rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o644); err != nil {
				t.Skipf("no named pipes here: %v", err)
			}
			err := loadWithin(t, allSourcesLayer(root), path)
			if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "pipe") {
				t.Fatalf("want a refusal naming %s, got %v", path, err)
			}
		})
	}
}

func TestLoad_ALinkToAPipeInsideTheProjectIsRefused(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "fifo")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	link := filepath.Join(root, ".agnostic-ai", "rules", "l.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, pipe, link)
	err := loadWithin(t, allSourcesLayer(root), pipe)
	if err == nil || !strings.Contains(err.Error(), "pipe") {
		t.Fatalf("want a refusal that names the pipe, got %v", err)
	}
}

// /dev/zero never ends, so the cap bounds a regression to 8 MiB.
func TestLoad_ALinkToADeviceIsRefusedEvenWhereLinksAreNotChecked(t *testing.T) {
	for _, device := range []string{"/dev/zero", "/dev/null"} {
		t.Run(device, func(t *testing.T) {
			if _, err := os.Stat(device); err != nil {
				t.Skip(err)
			}
			root := t.TempDir()
			link := filepath.Join(root, ".agnostic-ai", "rules", "l.md")
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, device, link)
			layer := allSourcesLayer(root)
			layer.ReadRoot = "" // the user level checks no links
			err := loadWithin(t, layer)
			if err == nil || !strings.Contains(err.Error(), "device") {
				t.Fatalf("want a refusal that names the device, got %v", err)
			}
			// With links checked, the link leaving the project is the refusal.
			if err := loadWithin(t, allSourcesLayer(root)); err == nil {
				t.Fatal("a link to a device must not load")
			}
		})
	}
}

func TestLoad_AnIncludeThatIsAPipeIsRefused(t *testing.T) {
	root := t.TempDir()
	writeSpecFile(t, root, "reviews/r.md", "---\nname: r\ndescription: d\n---\n@fifo\n")
	pipe := filepath.Join(root, "fifo")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	err := loadWithin(t, allSourcesLayer(root), pipe)
	if err == nil || !strings.Contains(err.Error(), "pipe") {
		t.Fatalf("want a refusal that names the pipe, got %v", err)
	}
}

// A pre-walk that refuses a pipe leaves a gap before the load opens the
// file. Swap a regular file and a pipe onto one name while the load runs:
// whichever it meets, it must return.
func TestLoad_AFileSwappedForAPipeWhileLoadingNeverWaits(t *testing.T) {
	root := t.TempDir()
	path := writeSpecFile(t, root, "rules/r.md", "---\nname: r\ndescription: d\n---\nbody\n")
	dir := filepath.Dir(path)
	stop := make(chan struct{})
	swapped := make(chan struct{})
	go func() {
		defer close(swapped)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			tmp := filepath.Join(dir, "swap.tmp")
			if i%2 == 0 {
				if syscall.Mkfifo(tmp, 0o644) != nil {
					return
				}
			} else if os.WriteFile(tmp, []byte("---\nname: r\ndescription: d\n---\nbody\n"), 0o644) != nil {
				return
			}
			_ = os.Rename(tmp, path)
		}
	}()
	t.Cleanup(func() { close(stop); <-swapped })
	deadline := time.After(20 * time.Second)
	for range 300 {
		done := make(chan struct{})
		go func() {
			_, _ = LoadLayered([]Layer{allSourcesLayer(root)})
			close(done)
		}()
		select {
		case <-done:
		case <-deadline:
			t.Fatal("the load waits on a file swapped for a pipe")
		}
	}
}
