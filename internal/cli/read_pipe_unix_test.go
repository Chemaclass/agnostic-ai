//go:build unix

package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func mkPipe(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
	})
}

func returnsWithin(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		fn()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s waits on a pipe", what)
	}
}

func TestPlannedRead_RefusesAPipeItFallsBackTo(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "fifo")
	mkPipe(t, pipe)
	returnsWithin(t, "plannedRead", func() {
		if _, err := plannedRead(map[string][]byte{})(pipe); err == nil {
			t.Error("want a refusal for a pipe")
		}
	})
}

// The asset walk lists only regular files, so a file swapped for a pipe
// after the listing is the case: swap while the copy runs.
func TestAddUserSkill_AnAssetSwappedForAPipeNeverWaits(t *testing.T) {
	dir := t.TempDir()
	skill := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(skill, []byte("---\nname: s\ndescription: d\n---\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	asset := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(asset, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := spec.Entry{Kind: spec.KindSkill, Name: "s", Path: skill, Meta: map[string]any{"name": "s", "description": "d"}, Body: "b\n"}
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
			} else if os.WriteFile(tmp, []byte("x"), 0o755) != nil {
				return
			}
			_ = os.Rename(tmp, asset)
		}
	}()
	t.Cleanup(func() {
		close(stop)
		<-swapped
		if f, err := os.OpenFile(asset, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			_ = f.Close()
		}
	})
	deadline := time.After(20 * time.Second)
	for range 300 {
		done := make(chan struct{})
		go func() {
			_ = addUserSkill(t.TempDir(), entry, "claude", false, nil, func(string, []byte, fs.FileMode) error { return nil }, adapters.DiscardNotes)
			close(done)
		}()
		select {
		case <-done:
		case <-deadline:
			t.Fatal("the copy waits on an asset swapped for a pipe")
		}
	}
}
