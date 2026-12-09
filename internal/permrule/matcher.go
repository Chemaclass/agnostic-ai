package permrule

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var exactMatcher = regexp.MustCompile(`^[A-Za-z0-9_\-, |]+$`)

// Matches follows Claude Code's matcher rules, which Codex shares: empty
// or `*` matches everything; letters, digits, `_`, `-`, spaces, `,`, and
// `|` list exact names separated by `|` or `,`; anything else is a
// regular expression.
func Matches(matcher, value string) (bool, error) {
	if matcher == "" || matcher == "*" {
		return true, nil
	}
	if exactMatcher.MatchString(matcher) {
		names := strings.FieldsFunc(matcher, func(r rune) bool { return r == '|' || r == ',' })
		return slices.ContainsFunc(names, func(n string) bool { return strings.TrimSpace(n) == value }), nil
	}
	re, err := regexp.Compile(matcher)
	if err != nil {
		return false, errors.Join(fmt.Errorf("matcher %q", matcher), err)
	}
	return re.MatchString(value), nil
}
