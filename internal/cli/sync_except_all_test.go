package cli

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// checkoutSnapshot maps every directory and file under root to its
// bytes, so a test can tell that a command changed nothing at all.
func checkoutSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// Excluding every target must never widen to every target: the run
// fails, names what --except removed, and changes nothing on disk, not
// even the command lock or the .gitignore block.
func TestSync_ExceptEveryTarget_FailsAndWritesNothing(t *testing.T) {
	for _, extra := range [][]string{nil, {"--plan"}, {"--check"}, {"--dry-run"}} {
		dir := setupFilterFixture(t)
		testutil.Chdir(t, dir)
		silence(t)
		before := checkoutSnapshot(t, dir)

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
		if after := checkoutSnapshot(t, dir); !maps.Equal(before, after) {
			t.Errorf("%v changed the checkout:\nbefore %v\nafter  %v", args, keysOf(before), keysOf(after))
		}
	}
}

func TestSyncUser_ExceptEveryTarget_Fails(t *testing.T) {
	dir := setupFilterFixture(t)
	testutil.Chdir(t, dir)
	home := t.TempDir()
	t.Setenv("HOME", home)
	silence(t)
	beforeDir, beforeHome := checkoutSnapshot(t, dir), checkoutSnapshot(t, home)

	_, err := runCLI(t, "sync", "--scope", "user", "-t", "claude", "--except", "claude")
	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Fatalf("code = %q (err %v), want %q", errs.CodeOf(err), err, errs.CodeFlagConflict)
	}
	if !strings.Contains(err.Error(), "--except leaves no target to sync: it excludes claude") {
		t.Errorf("error = %q", err)
	}
	if !maps.Equal(beforeDir, checkoutSnapshot(t, dir)) || !maps.Equal(beforeHome, checkoutSnapshot(t, home)) {
		t.Error("user sync changed files before it failed")
	}
}
