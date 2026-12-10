package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriter_RefusesAWriteThatLandsOutside(t *testing.T) {
	inside, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(inside, "out")); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "kept.md"), []byte("real\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writer := NewWriter(inside)

	refused := map[string]func() error{
		"write through a folder link": func() error { return writer.Write(filepath.Join(inside, "out", "kept.md"), []byte("x"), 0o644) },
		"new file through a folder link": func() error {
			return writer.WriteMode(filepath.Join(inside, "out", "new.md"), []byte("x"), 0o644)
		},
		"replace through a folder link": func() error { return writer.Replace(filepath.Join(inside, "out", "kept.md"), []byte("x"), 0o644) },
		"create through a folder link":  func() error { return writer.Create(filepath.Join(inside, "out", "c.md"), []byte("x"), 0o644) },
		"folder through a folder link":  func() error { return writer.MkdirAll(filepath.Join(inside, "out", "a", "b"), 0o755) },
		"remove through a folder link":  func() error { return writer.Remove(filepath.Join(inside, "out", "kept.md")) },
		"write outside the root":        func() error { return writer.Write(filepath.Join(outside, "kept.md"), []byte("x"), 0o644) },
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

	if err := writer.Write(filepath.Join(inside, "a.md"), []byte("x"), 0o644); err != nil {
		t.Errorf("a write inside the root: %v", err)
	}
	if err := writer.MkdirAll(filepath.Join(inside, "d", "e"), 0o755); err != nil {
		t.Errorf("a folder inside the root: %v", err)
	}
	if err := writer.Remove(filepath.Join(inside, "out")); err != nil {
		t.Errorf("removing the link itself: %v", err)
	}
}

func TestWriter_WritesWithinDistinctRoots(t *testing.T) {
	firstRoot, secondRoot := t.TempDir(), t.TempDir()
	first, second := NewWriter(firstRoot), NewWriter(secondRoot)
	firstPath, secondPath := filepath.Join(firstRoot, "one.md"), filepath.Join(secondRoot, "two.md")
	if err := first.Write(firstPath, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := second.Write(secondPath, []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(firstPath); err != nil || string(data) != "one\n" {
		t.Errorf("first write = %q, %v", data, err)
	}
	if data, err := os.ReadFile(secondPath); err != nil || string(data) != "two\n" {
		t.Errorf("second write = %q, %v", data, err)
	}
	if err := Write(filepath.Join(t.TempDir(), "three.md"), []byte("three\n"), 0o644); err != nil {
		t.Errorf("ordinary write: %v", err)
	}
}
