package cli

import (
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// cleanup and revert take the project lock in their real runs, so a
// lock path that is not a file stops the dry run with the same words (#4870).
func TestCleanupAndRevert_DryRunRefusesAFolderAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	for _, command := range []string{"cleanup", "revert"} {
		t.Run(command, func(t *testing.T) {
			var errs [2]error
			for i, args := range [][]string{{command, "--dry-run"}, {command}} {
				dir := setupFixture(t)
				testutil.Chdir(t, dir)
				silence(t)
				mkdirAll(t, filepath.Join(dir, ".agnostic-ai", projectLockName))
				_, errs[i] = runCLI(t, args...)
			}
			requireSameLockPathError(t, errs)
		})
	}
}

func requireSameLockPathError(t *testing.T, errs [2]error) {
	t.Helper()
	for i, err := range errs {
		if err == nil {
			t.Fatalf("run %d succeeded, want a lock path refusal", i)
		}
	}
	if errs[0].Error() != errs[1].Error() {
		t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
	}
}
