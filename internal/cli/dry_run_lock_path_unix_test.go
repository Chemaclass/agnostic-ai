//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestCleanupAndRevert_DryRunRefusesAPipeAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	for _, command := range []string{"cleanup", "revert"} {
		t.Run(command, func(t *testing.T) {
			var errs [2]error
			for i, args := range [][]string{{command, "--dry-run"}, {command}} {
				dir := setupFixture(t)
				testutil.Chdir(t, dir)
				silence(t)
				fifoAt(t, filepath.Join(dir, ".agnostic-ai", projectLockName))
				_, errs[i] = runCLI(t, args...)
			}
			requireSameLockPathError(t, errs)
		})
	}
}

// The real run opens the lock file to write, so a lock file the user
// cannot write stops the dry run with the same words (#4881).
func TestCleanupAndRevert_DryRunRefusesAReadOnlyLockFileAsTheRealRunDoes(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens a read-only file to write")
	}
	for _, command := range []string{"cleanup", "revert"} {
		t.Run(command, func(t *testing.T) {
			var errs [2]error
			for i, args := range [][]string{{command, "--dry-run"}, {command}} {
				dir := setupFixture(t)
				testutil.Chdir(t, dir)
				silence(t)
				lockPath := filepath.Join(dir, ".agnostic-ai", projectLockName)
				writeFile(t, lockPath, "")
				if err := os.Chmod(lockPath, 0o400); err != nil {
					t.Fatal(err)
				}
				_, errs[i] = runCLI(t, args...)
			}
			requireSameLockPathError(t, errs)
		})
	}
}
