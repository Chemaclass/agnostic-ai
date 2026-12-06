package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// sync, migrate and packs apply take the project lock in their real runs,
// so a lock path that is not a file stops their previews with the same
// words (#4873).
func TestSync_PreviewRefusesAFolderAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	for _, preview := range []string{"--dry-run", "--plan"} {
		t.Run(preview, func(t *testing.T) {
			requireSameLockPathError(t, previewAndRealRun(t, [2][]string{{"sync", preview}, {"sync"}}, syncLockFixture, folderAt))
		})
	}
}

func TestSync_PreviewRefusesAnEmptyExceptBeforeTheLockPathAsTheRealRunDoes(t *testing.T) {
	for _, preview := range []string{"--dry-run", "--plan"} {
		t.Run(preview, func(t *testing.T) {
			args := [2][]string{{"sync", "-t", "claude", "--except", "claude", preview}, {"sync", "-t", "claude", "--except", "claude"}}
			errs := previewAndRealRun(t, args, syncLockFixture, folderAt)
			requireSameLockPathError(t, errs)
			if !strings.Contains(errs[0].Error(), "--except leaves no target to sync") {
				t.Errorf("want the --except refusal first, got %q", errs[0])
			}
		})
	}
}

func TestMigrate_DryRunRefusesAFolderAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	requireSameLockPathError(t, previewAndRealRun(t, [2][]string{{"migrate", "--dry-run"}, {"migrate"}}, migrateLockFixture, folderAt))
}

func TestPacksApply_DryRunRefusesAFolderAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	args := [2][]string{
		{"packs", "apply", packApplyFixtureSource, "--targets", "claude", "--dry-run"},
		{"packs", "apply", packApplyFixtureSource, "--targets", "claude"},
	}
	requireSameLockPathError(t, previewAndRealRun(t, args, packApplyLockFixture, folderAt))
}

func TestPacksApply_DryRunPassesWhileAnotherCommandHoldsTheLock(t *testing.T) {
	makePackApplyFixture(t, false)
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	lock, err := openPackApplyLock(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude", "--dry-run")
}

// previewAndRealRun runs each command in a fresh project from setup, in a
// subtest that restores the working folder, with place putting a lock
// path that is not a file in it. A skipped subtest skips the caller.
func previewAndRealRun(t *testing.T, args [2][]string, setup func(*testing.T) string, place func(*testing.T, string)) [2]error {
	t.Helper()
	var errs [2]error
	skipped := false
	for i := range args {
		t.Run(args[i][len(args[i])-1], func(t *testing.T) {
			defer func() { skipped = skipped || t.Skipped() }()
			dir := setup(t)
			place(t, filepath.Join(dir, ".agnostic-ai", projectLockName))
			_, errs[i] = runCLI(t, args[i]...)
		})
	}
	if skipped {
		t.Skip("the lock path could not be placed")
	}
	return errs
}

func folderAt(t *testing.T, at string) {
	t.Helper()
	mkdirAll(t, at)
}

func syncLockFixture(t *testing.T) string {
	t.Helper()
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	return dir
}

func migrateLockFixture(t *testing.T) string {
	t.Helper()
	return migrationFixture(t, "config-file-name")
}

func packApplyLockFixture(t *testing.T) string {
	t.Helper()
	makePackApplyFixture(t, false)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
