package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestImportTraeHooks_AbsentFileImportsNothing guards the no-op path: a
// Trae project with no hook file must still import cleanly.
func TestImportTraeHooks_AbsentFileImportsNothing(t *testing.T) {
	dir := t.TempDir()
	n, err := importTraeHooks(dir, filepath.Join(dir, "hooks"))
	if err != nil {
		t.Fatalf("importTraeHooks: %v", err)
	}
	if n != 0 {
		t.Errorf("expected 0 hooks from an absent file, got %d", n)
	}
}

// TestImportTraeHooks_ZeroLoopLimitStaysOff proves a `loop_limit` the
// vendor treats as unset does not reach the spec. Trae falls back to its
// default of 5 for an absent key and for a value "less than or equal to
// 0" alike, so writing `loop_limit: 0` would emit a key the next sync
// then drops, and the round-trip would never reach a fixed point.
func TestImportTraeHooks_ZeroLoopLimitStaysOff(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".trae", "hooks.json"),
		`{"version":1,"hooks":{"Stop":[{"matcher":"","loop_limit":0,"hooks":[{"type":"command","command":"echo done"}]}]}}`)

	dst := filepath.Join(dir, "hooks")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	n, err := importTraeHooks(dir, dst)
	if err != nil {
		t.Fatalf("importTraeHooks: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 hook, got %d", n)
	}
	for _, body := range readHookSpecs(t, dst) {
		if strings.Contains(body, "loop_limit") {
			t.Errorf("zero loop_limit reached the spec:\n%s", body)
		}
	}
}
