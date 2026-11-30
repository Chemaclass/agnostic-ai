package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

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
