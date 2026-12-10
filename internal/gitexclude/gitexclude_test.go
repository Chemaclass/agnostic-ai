package gitexclude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/atomicfile"
	"github.com/chemaclass/agnostic-ai/internal/filelock"
)

func TestUpdatePreservesConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "info", "exclude")
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := Update(path, func(content string) string { return content + fmt.Sprintf("entry-%d\n", i) }); err != nil {
				t.Errorf("update %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		if !strings.Contains(string(data), fmt.Sprintf("entry-%d\n", i)) {
			t.Errorf("missing entry %d", i)
		}
	}
}

func TestGuardUpdatesUnderHeldLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "info", "exclude")
	guard, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Release()
	if err := guard.Update(path, func(string) string { return "private/\n" }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "private/\n" {
		t.Errorf("got %q", data)
	}
	other := filepath.Join(t.TempDir(), "info", "exclude")
	if err := guard.Update(other, func(string) string { return "unsafe" }); err == nil {
		t.Error("expected an error for a different lock path")
	}
}

func TestGuardExcludesAnotherOpenFile(t *testing.T) {
	if !filelock.NativeSupported {
		t.Skip("requires native file locking")
	}
	dir := t.TempDir()
	guard, err := Acquire(filepath.Join(dir, "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Release()

	file, err := os.OpenFile(filepath.Join(dir, "agnostic-ai-exclude.lock"), os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	release, err := filelock.TryLock(file)
	if release != nil {
		release()
		t.Error("acquired a lock held by the exclude guard")
	}
	if !filelock.HeldElsewhere(err) {
		t.Errorf("error = %v, want the lock contention error", err)
	}
}

func TestUpdateReplacesTheFileWhole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "exclude")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(dir, "held")
	if err := os.Link(path, held); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := Update(path, func(c string) string { return c + "new\n" }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(held); string(got) != "old\n" {
		t.Errorf("file was rewritten in place: %q", got)
	}
}

func TestGuard_UpdatesWithWritersForDistinctRoots(t *testing.T) {
	if !filelock.NativeSupported {
		t.Skip("requires native file locking")
	}
	firstRoot, secondRoot := t.TempDir(), t.TempDir()
	firstPath := filepath.Join(firstRoot, "info", "exclude")
	secondPath := filepath.Join(secondRoot, "info", "exclude")
	first, err := AcquireWithWriter(firstPath, atomicfile.NewWriter(firstRoot))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()

	if err := UpdateWithWriter(secondPath, func(string) string { return "second/\n" }, atomicfile.NewWriter(secondRoot)); err != nil {
		t.Fatal(err)
	}
	if err := first.Update(firstPath, func(string) string { return "first/\n" }); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(firstPath); err != nil || string(data) != "first/\n" {
		t.Errorf("first exclude = %q, %v", data, err)
	}
	if data, err := os.ReadFile(secondPath); err != nil || string(data) != "second/\n" {
		t.Errorf("second exclude = %q, %v", data, err)
	}
}
