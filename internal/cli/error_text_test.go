package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestErrorText_AddsTheRegistryFixToACodedError(t *testing.T) {
	testutil.TempCwd(t)
	err := errs.Coded(errs.CodeConfigMissing, "read config: no agnostic-ai.yaml in .")

	got := ErrorText(err)

	if !strings.HasPrefix(got, "[AAI-003] read config") || !strings.Contains(got, "\n  fix: Run `agnostic-ai init`") {
		t.Errorf("got %q", got)
	}
}

func TestErrorText_LeavesAPlainErrorAlone(t *testing.T) {
	if got := ErrorText(errors.New("boom")); got != "boom" {
		t.Errorf("got %q", got)
	}
}

func TestErrorText_RequiresKeepsOnlyTheContextualFix(t *testing.T) {
	setRunningVersion(t, "v0.89.0")
	cases := []struct {
		name      string
		requires  string
		userLevel bool
		fix       string
	}{
		{"newer project binary", "0.88.0", false, "`agnostic-ai upgrade --requires`"},
		{"older project binary", ">=0.90.0", false, "`agnostic-ai upgrade`"},
		{"newer global binary", "0.88.0", true, "update `requires` and the schema"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := requireVersionInScope("agnostic-ai.yaml", c.requires, c.userLevel)
			if err == nil {
				t.Fatal("expected an unmet version requirement")
			}
			got := ErrorText(err)
			if got != err.Error() {
				t.Errorf("appended generic guidance to a contextual fix:\n%s", got)
			}
			if strings.Count(got, c.fix) != 1 {
				t.Errorf("want one contextual fix %q, got:\n%s", c.fix, got)
			}
			for _, unwanted := range []string{"PATH shadows", "For an older binary", "user source config"} {
				if strings.Contains(got, unwanted) {
					t.Errorf("unrelated guidance %q in:\n%s", unwanted, got)
				}
			}
		})
	}
}

// A name holding "\r\n" in an error leaves no raw carriage return on the
// terminal, alone or beside the next step the error names (#4735).
func TestErrorText_LeavesNoRawCarriageReturnFromAName(t *testing.T) {
	for _, err := range []error{
		errors.New("read .claude/rules/a\r\nb\x1b[31mc.md: permission denied"),
		errors.New("2 problems:\n  refusing to read .claude/rules/a\r\nb.md: it is a link outside the project\n  other"),
		&fixedError{err: errors.New("bad name a\r\nb"), fix: "rename it"},
		errors.New("refusing to read .claude/rules/a\r\nb.md: it is a link outside the project"),
		errors.New("read .claude/rules/a\r\nb.md: open .claude/rules/a\r\nb.md: permission denied"),
	} {
		if got := ErrorText(err); strings.Contains(got, "\r") {
			t.Errorf("ErrorText(%q) = %q, holds a raw carriage return", err.Error(), got)
		}
	}
}
