//go:build unix

package atomicfile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWrite_NewFileHonorsUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	path := filepath.Join(t.TempDir(), "fresh")
	if err := Write(path, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

// Target names the file a write replaces as the write itself finds it:
// a chain of links, a broken end, and a ".." under a linked folder.
func TestTarget_FollowsLinksAsTheWriteDoes(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "a", "b", "cfg"), 0o755))
	must(os.Symlink(filepath.Join("a", "b", "cfg"), filepath.Join(dir, "link")))
	must(os.Symlink(filepath.Join("..", "AGENTS.md"), filepath.Join(dir, "a", "b", "cfg", "CLAUDE.md")))
	must(os.Symlink("middle", filepath.Join(dir, "first")))
	must(os.Symlink("end", filepath.Join(dir, "middle")))
	must(os.WriteFile(filepath.Join(dir, "plain"), []byte("x"), 0o444))

	for name, want := range map[string]string{
		filepath.Join("link", "CLAUDE.md"): filepath.Join(dir, "a", "b", "AGENTS.md"),
		"first":                            filepath.Join(dir, "end"),
		"plain":                            filepath.Join(dir, "plain"),
		"missing":                          filepath.Join(dir, "missing"),
	} {
		got, err := Target(filepath.Join(dir, name))
		if err != nil || got != want {
			t.Errorf("Target(%s) = %q, %v; want %q", name, got, err, want)
		}
	}
	// The write replaces the same file.
	must(Write(filepath.Join(dir, "link", "CLAUDE.md"), []byte("y"), 0o644))
	if data, err := os.ReadFile(filepath.Join(dir, "a", "b", "AGENTS.md")); err != nil || string(data) != "y" {
		t.Errorf("the write changed another file: %q, %v", data, err)
	}
}
