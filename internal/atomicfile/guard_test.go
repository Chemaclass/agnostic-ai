package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardWritesOutside_RefusesAWriteThatLandsOutside(t *testing.T) {
	inside, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(inside, "out")); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "kept.md"), []byte("real\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	restore := GuardWritesOutside(inside)
	defer restore()

	refused := map[string]func() error{
		"write through a folder link": func() error { return Write(filepath.Join(inside, "out", "kept.md"), []byte("x"), 0o644) },
		"new file through a folder link": func() error {
			return WriteMode(filepath.Join(inside, "out", "new.md"), []byte("x"), 0o644)
		},
		"replace through a folder link": func() error { return Replace(filepath.Join(inside, "out", "kept.md"), []byte("x"), 0o644) },
		"create through a folder link":  func() error { return Create(filepath.Join(inside, "out", "c.md"), []byte("x"), 0o644) },
		"folder through a folder link":  func() error { return MkdirAll(filepath.Join(inside, "out", "a", "b"), 0o755) },
		"remove through a folder link":  func() error { return Remove(filepath.Join(inside, "out", "kept.md")) },
		"write outside the root":        func() error { return Write(filepath.Join(outside, "kept.md"), []byte("x"), 0o644) },
	}
	for name, write := range refused {
		t.Run(name, func(t *testing.T) {
			if err := write(); err == nil || !strings.Contains(err.Error(), "outside the preview copy") {
				t.Errorf("got %v, want a refusal", err)
			}
		})
	}
	if data, err := os.ReadFile(filepath.Join(outside, "kept.md")); err != nil || string(data) != "real\n" {
		t.Errorf("the outside file changed: %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Errorf("the outside folder holds %d entries, want 1", len(entries))
	}

	if err := Write(filepath.Join(inside, "a.md"), []byte("x"), 0o644); err != nil {
		t.Errorf("a write inside the root: %v", err)
	}
	if err := MkdirAll(filepath.Join(inside, "d", "e"), 0o755); err != nil {
		t.Errorf("a folder inside the root: %v", err)
	}
	if err := Remove(filepath.Join(inside, "out")); err != nil {
		t.Errorf("removing the link itself: %v", err)
	}
}

func TestGuardWritesOutside_EndsOnRestore(t *testing.T) {
	inside, outside := t.TempDir(), t.TempDir()
	GuardWritesOutside(inside)()
	if err := Write(filepath.Join(outside, "a.md"), []byte("x"), 0o644); err != nil {
		t.Errorf("a write after restore: %v", err)
	}
	if got := GuardedRoot(); got != "" {
		t.Errorf("guarded root after restore = %q", got)
	}
}
