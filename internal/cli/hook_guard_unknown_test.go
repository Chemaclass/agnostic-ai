package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Outside a project a wrong guard name is named on stderr and exits 0,
// so a user-level hook never fails every tool event.
func TestHookGuard_NamesAnUnknownGuardOutsideAProjectAndExitsZero(t *testing.T) {
	testutil.TempCwd(t)
	const message = `unknown guard "bogus": want after-edit or stop`

	var stdout, stderr bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"hook", "guard", "bogus"})
	if err := root.Execute(); err != nil || stdout.String() != "" || stderr.String() != message+"\n" {
		t.Errorf("err = %v, stdout = %q, stderr = %q", err, stdout.String(), stderr.String())
	}
	for _, guard := range []string{"after-edit", "stop"} {
		if out, err := runHookGuard(t, "{}", guard); err != nil || out != "" {
			t.Errorf("%s outside a project must stay silent: %v %q", guard, err, out)
		}
	}

	// Inside a project the same name still fails, as a usage mistake.
	guardProject(t)
	if _, err := runHookGuard(t, "", "bogus"); errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), message) {
		t.Errorf("in a project: err = %v", err)
	}
}
