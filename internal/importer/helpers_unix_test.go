//go:build unix

package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil/importtest"
)

func bigFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("a", projectfs.MaxFileBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pipeAt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	mkPipe(t, path)
}

func returnsWithin(t *testing.T, what string, fn func()) {
	t.Helper()
	importtest.ReturnsWithin(t, what, fn)
}

func mkPipe(t *testing.T, path string) {
	t.Helper()
	importtest.MkPipe(t, path)
}
