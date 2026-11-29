package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestExplain_InputErrorsNameEveryAcceptedForm(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	for _, tc := range []struct {
		args []string
		code errs.Code
		want string
	}{
		{[]string{"explain"}, errs.CodeFlagConflict, "explain needs a spec path, an AAI-NNN or LINTNNN code, --file, --context, or --inputs"},
		{[]string{"explain", "--target", "claude"}, errs.CodeFlagConflict, "--target needs --file or --context"},
		{[]string{"explain", "--context", "--target", "windsurf"}, errs.CodeSyncTargetUnknown, "windsurf is not in this run's targets (claude, cursor)"},
		{[]string{"explain", "--context", "--target", "nope"}, errs.CodeSyncTargetUnknown, "unknown target: nope"},
		{[]string{"explain", "--file", "a.go", "--target", "codex"}, errs.CodeSyncTargetUnknown, "codex is not in this run's targets (claude, cursor)"},
	} {
		_, err := runCLI(t, tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) || errs.CodeOf(err) != tc.code {
			t.Errorf("%v: got %v, want %s %q", tc.args, err, tc.code, tc.want)
		}
	}
}
