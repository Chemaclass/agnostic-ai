package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A source name that cannot run fails before any preview prints a total.
func TestImport_DryRunOfABadSourcePrintsOnlyTheError(t *testing.T) {
	nativeImportProject(t, "claude")
	for _, args := range [][]string{
		{"import", "bogus", "--dry-run"},
		{"import", "all", "claude", "--dry-run"},
		{"import", "bogus", "--dry-run", "--diff"},
		{"import", "claude", "bogus", "--dry-run"},
	} {
		out, _, err := importOutput(t, args...)
		if err == nil {
			t.Errorf("%v: want an error", args)
		}
		if out != "" {
			t.Errorf("%v printed a plan next to the error:\n%s", args, out)
		}
	}
}

// Without a project there is nothing to preview either.
func TestImport_DryRunWithoutAConfigPrintsOnlyTheError(t *testing.T) {
	isolateGit(t)
	testutil.TempCwd(t)
	for _, args := range [][]string{{"import", "codex", "--dry-run"}, {"import", "codex", "--dry-run", "--diff"}} {
		out, _, err := importOutput(t, args...)
		if err == nil || out != "" {
			t.Errorf("%v: err=%v, stdout:\n%s", args, err, out)
		}
	}
}
