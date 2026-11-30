package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// failTempWriteHalfway makes the staged write stop after half the bytes,
// as a full disk would.
func failTempWriteHalfway(t *testing.T) {
	t.Helper()
	previous := writeTemp
	writeTemp = func(f *os.File, data []byte) (int, error) {
		n, _ := f.Write(data[:len(data)/2])
		return n, errors.New("no space left on device")
	}
	t.Cleanup(func() { writeTemp = previous })
}

func assertOnlyEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s holds %v, want %v", dir, got, want)
	}
}

func TestWrite_APartialStagedWriteKeepsThePreviousBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "outputs.lock")
	if err := os.WriteFile(path, []byte("previous\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	failTempWriteHalfway(t)

	if err := Write(path, []byte("the new manifest\n"), 0o644); err == nil {
		t.Fatal("want the staged write failure")
	}

	if got, _ := os.ReadFile(path); string(got) != "previous\n" {
		t.Errorf("path = %q, want the previous bytes", got)
	}
	assertOnlyEntries(t, dir, "outputs.lock")
}

func TestWrite_APartialStagedWriteThroughALinkKeepsTheLinkAndItsTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.lock")
	link := filepath.Join(dir, "outputs.lock")
	if err := os.WriteFile(target, []byte("previous\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.lock", link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	failTempWriteHalfway(t)

	if err := Write(link, []byte("the new manifest\n"), 0o644); err == nil {
		t.Fatal("want the staged write failure")
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "previous\n" {
		t.Errorf("target = %q, want the previous bytes", got)
	}
	assertOnlyEntries(t, dir, "outputs.lock", "real.lock")
}
