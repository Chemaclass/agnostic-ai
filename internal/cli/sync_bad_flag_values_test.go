package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
)

// --jobs -1 printed an error code and a fix while these bad values printed
// a bare line. Every bad flag value now carries the same code.
func TestSync_BadFlagValuesCarryTheFlagConflictCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"format", validateCheckFormat("bogus"), `--format: expected "human" or "github", got "bogus"`},
		{"gitignore", validateGitignoreFlag("maybe"), `--gitignore: expected on or off, got "maybe"`},
		{"against", validateAgainst("foo", true, false, false, false), `--against: expected "index" or "HEAD", got "foo"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if errs.CodeOf(c.err) != errs.CodeFlagConflict {
				t.Errorf("code = %q (err %v), want %q", errs.CodeOf(c.err), c.err, errs.CodeFlagConflict)
			}
			if c.err == nil || c.err.Error() != "[AAI-302] "+c.want {
				t.Errorf("message = %v, want %q", c.err, c.want)
			}
		})
	}
}
