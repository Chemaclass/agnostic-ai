//go:build !windows

package importer

import (
	"path/filepath"
	"testing"
)

func TestReplacePathPrefix_ReplacesOnlyAWholeFolder(t *testing.T) {
	dir := filepath.Join("tmp", "source-12")
	msg := "write " + filepath.Join(dir, "a.md") + ": " + filepath.Join("tmp", "source-123", "b.md") + ", " + dir + ": x"
	want := "write " + filepath.Join("rules", "a.md") + ": " + filepath.Join("tmp", "source-123", "b.md") + ", rules: x"
	if got := replacePathPrefix(msg, dir, "rules"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
