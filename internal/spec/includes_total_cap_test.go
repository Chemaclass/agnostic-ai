package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A review's `@path` lines inline their file each time, so the cap is on
// the bytes all of them pull in.
func TestResolveIncludes_RefusesIncludesOverTheCapInTotal(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(strings.Repeat("a", 200_000)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("@b.md\n", 60)
	_, err := resolveIncludes(body, root)
	if err == nil || !strings.Contains(err.Error(), "8388608") || !strings.Contains(err.Error(), "b.md") {
		t.Fatalf("want a refusal naming the line and the limit, got %v", err)
	}
	if out, err := resolveIncludes(strings.Repeat("@b.md\n", 20), root); err != nil || len(out) < 20*200_000 {
		t.Fatalf("4 MB of includes must resolve, got %d bytes, %v", len(out), err)
	}
	if config.MaxFileBytes != 8<<20 {
		t.Fatal("the test assumes the 8 MiB limit")
	}
}
