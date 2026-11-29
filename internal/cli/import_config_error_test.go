package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImport_MissingConfigErrorLeadsWithItsCode(t *testing.T) {
	isolateGit(t)
	testutil.TempCwd(t)
	for _, args := range [][]string{{"import", "claude"}, {"import", "all"}} {
		_, _, err := importOutput(t, args...)
		if errs.CodeOf(err) != errs.CodeConfigMissing {
			t.Fatalf("%v: want the missing config code, got %v", args, err)
		}
		text := ErrorText(err)
		if !strings.HasPrefix(text, "[AAI-003]") {
			t.Errorf("%v: the code must come first: %q", args, text)
		}
		if n := strings.Count(text, "agnostic-ai init"); n != 1 {
			t.Errorf("%v: init advice appears %d times, want 1: %q", args, n, text)
		}
	}
}
