package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFlush_AcceptsEveryKindOfPathASyncChanges(t *testing.T) {
	dir := t.TempDir()
	written := filepath.Join(dir, "new", "nested", "out.md")
	if err := os.MkdirAll(filepath.Dir(written), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteUnflushed(written, []byte("new bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(written, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	paths := []string{
		written,
		written,
		link,
		filepath.Join(dir, "dangling"),
		filepath.Join(dir, "removed.md"),
		filepath.Join(dir, "pruned", "folder", "removed.md"),
		filepath.Dir(written),
	}
	if err := os.Symlink(filepath.Join(dir, "nowhere"), paths[3]); err != nil {
		t.Fatal(err)
	}

	if err := Flush(paths); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	got, err := os.ReadFile(written)
	if err != nil || string(got) != "new bytes" {
		t.Fatalf("after Flush the output reads %q, %v", got, err)
	}
}

func TestFlush_NoPathsDoesNothing(t *testing.T) {
	if err := Flush(nil); err != nil {
		t.Fatalf("Flush(nil): %v", err)
	}
}
