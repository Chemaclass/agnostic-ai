//go:build !windows

package cli

import (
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
