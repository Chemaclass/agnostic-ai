//go:build !windows

package cli

import "testing"

func TestSync_PreviewRefusesAPipeAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	for _, preview := range []string{"--dry-run", "--plan"} {
		t.Run(preview, func(t *testing.T) {
			requireSameLockPathError(t, previewAndRealRun(t, [2][]string{{"sync", preview}, {"sync"}}, syncLockFixture, fifoAt))
		})
	}
}

func TestMigrate_DryRunRefusesAPipeAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	requireSameLockPathError(t, previewAndRealRun(t, [2][]string{{"migrate", "--dry-run"}, {"migrate"}}, migrateLockFixture, fifoAt))
}

func TestPacksApply_DryRunRefusesAPipeAtTheLockPathAsTheRealRunDoes(t *testing.T) {
	args := [2][]string{
		{"packs", "apply", packApplyFixtureSource, "--targets", "claude", "--dry-run"},
		{"packs", "apply", packApplyFixtureSource, "--targets", "claude"},
	}
	requireSameLockPathError(t, previewAndRealRun(t, args, packApplyLockFixture, fifoAt))
}
