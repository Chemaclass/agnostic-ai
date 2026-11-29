package cli

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var looseCodeRe = regexp.MustCompile(`(?i)^(lint|aai)-?(\d{1,3})$`)

// canonicalCode returns arg as the code it loosely spells: `lint69` is
// LINT069 and `aai301` is AAI-301. A number no code has still comes back
// as a code, so the answer is "unknown code" and not "spec not found".
// Anything else, such as a spec name, comes back unchanged.
func canonicalCode(arg string) string {
	m := looseCodeRe.FindStringSubmatch(arg)
	if m == nil {
		return arg
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return arg
	}
	if strings.EqualFold(m[1], "lint") {
		return fmt.Sprintf("LINT%03d", n)
	}
	return fmt.Sprintf("AAI-%03d", n)
}
