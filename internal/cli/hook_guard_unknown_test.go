package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestHookGuard_RejectsAnUnknownGuardOutsideAProject(t *testing.T) {
	testutil.TempCwd(t)

	_, err := runHookGuard(t, "", "bogus")
	if err == nil || err.Error() != `unknown guard "bogus": want after-edit or stop` {
		t.Errorf("err = %v", err)
	}
	for _, guard := range []string{"after-edit", "stop"} {
		if out, err := runHookGuard(t, "{}", guard); err != nil || out != "" {
			t.Errorf("%s outside a project must stay silent: %v %q", guard, err, out)
		}
	}
}
