package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Excluding every target must never widen to every target: the run
// fails, names what --except removed, and writes nothing.
func TestSync_ExceptEveryTarget_FailsAndWritesNothing(t *testing.T) {
	for _, extra := range [][]string{nil, {"--plan"}, {"--check"}, {"--dry-run"}} {
		dir := setupFilterFixture(t)
		testutil.Chdir(t, dir)
		silence(t)

		args := append([]string{"sync", "--except", "claude,cursor"}, extra...)
		_, err := runCLI(t, args...)
		if err == nil {
			t.Fatalf("%v: want an error, got none", args)
		}
		if errs.CodeOf(err) != errs.CodeFlagConflict {
			t.Errorf("%v: code = %q, want %q", args, errs.CodeOf(err), errs.CodeFlagConflict)
		}
		want := "--except leaves no target to sync: it excludes claude, cursor"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v: error = %q, want it to contain %q", args, err, want)
		}
		for _, p := range []string{".claude", ".cursor", "CLAUDE.md", "AGENTS.md"} {
			if _, statErr := os.Lstat(filepath.Join(dir, p)); statErr == nil {
				t.Errorf("%v: wrote %s", args, p)
			}
		}
	}
}

func TestSyncUser_ExceptEveryTarget_Fails(t *testing.T) {
	dir := setupFilterFixture(t)
	testutil.Chdir(t, dir)
	t.Setenv("HOME", t.TempDir())
	silence(t)

	_, err := runCLI(t, "sync", "--scope", "user", "-t", "claude", "--except", "claude")
	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Fatalf("code = %q (err %v), want %q", errs.CodeOf(err), err, errs.CodeFlagConflict)
	}
	if !strings.Contains(err.Error(), "--except leaves no target to sync: it excludes claude") {
		t.Errorf("error = %q", err)
	}
}
