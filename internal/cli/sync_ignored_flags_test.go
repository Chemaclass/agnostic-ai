package cli

import (
	"maps"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An explicit --format human did nothing without --check either, yet it
// passed because it equals the default.
func TestSync_ExplicitFormatHumanWithoutCheckFailsAndWritesNothing(t *testing.T) {
	for _, args := range [][]string{
		{"sync", "--format", "human"},
		{"sync", "--scope", "user", "-t", "claude", "--format", "human"},
	} {
		dir := setupFilterFixture(t)
		testutil.Chdir(t, dir)
		home := t.TempDir()
		t.Setenv("HOME", home)
		silence(t)
		beforeDir, beforeHome := checkoutSnapshot(t, dir), checkoutSnapshot(t, home)

		_, err := runCLI(t, args...)
		if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "--format requires --check") {
			t.Errorf("%v: err = %v, want a --format requires --check flag conflict", args, err)
		}
		if !maps.Equal(beforeDir, checkoutSnapshot(t, dir)) || !maps.Equal(beforeHome, checkoutSnapshot(t, home)) {
			t.Errorf("%v changed files before it failed", args)
		}
	}
}

// A flag that cannot take effect ran as if it were absent. Each now fails
// with a coded flag conflict, as --scope user already did.
func TestValidateSyncFlags_RejectsFlagsThatCannotTakeEffect(t *testing.T) {
	cases := []struct {
		name string
		f    syncFlags
		want string
	}{
		{"format without check", syncFlags{format: checkFormatGitHub}, "--format requires --check"},
		{"watch-poll with check", syncFlags{format: checkFormatHuman, watchPoll: true, check: true}, "--watch-poll requires --watch"},
		{"watch-poll alone", syncFlags{format: checkFormatHuman, watchPoll: true}, "--watch-poll requires --watch"},
		{"plan with dry-run", syncFlags{format: checkFormatHuman, plan: true, dryRun: true}, "--plan cannot be combined with --dry-run"},
		{"watch with plan", syncFlags{format: checkFormatHuman, watch: true, plan: true}, "--watch and --plan are incompatible"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateSyncFlags(c.f)
			if errs.CodeOf(err) != errs.CodeFlagConflict {
				t.Fatalf("code = %q (err %v), want %q", errs.CodeOf(err), err, errs.CodeFlagConflict)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %q, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestValidateSyncFlags_KeepsValidCombinations(t *testing.T) {
	for _, f := range []syncFlags{
		{format: checkFormatHuman},
		{format: checkFormatGitHub, check: true},
		{format: checkFormatGitHub, check: true, plan: true},
		{format: checkFormatHuman, watch: true, watchPoll: true},
		{format: checkFormatHuman, plan: true, check: true},
		{format: checkFormatHuman, watch: true, dryRun: true},
	} {
		if err := validateSyncFlags(f); err != nil {
			t.Errorf("%+v: %v", f, err)
		}
	}
}
