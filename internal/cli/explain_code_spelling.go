package cli

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A lint code has three digits. An error code has three or more, as
// errs.IsCode reads it, so a longer number keeps all its digits.
var looseCodeRe = regexp.MustCompile(`(?i)^(?:(lint)-?(\d{1,3})|(aai)-?(\d+))$`)

// canonicalCode returns arg as the code it loosely spells: `lint69` is
// LINT069 and `aai301` is AAI-301. A number no code has still comes back
// as a code, so the answer is "unknown code" and not "spec not found".
// Anything else, such as a spec name, comes back unchanged.
func canonicalCode(arg string) string {
	m := looseCodeRe.FindStringSubmatch(arg)
	if m == nil {
		return arg
	}
	if m[1] != "" {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return arg
		}
		return fmt.Sprintf("LINT%03d", n)
	}
	digits := strings.TrimLeft(m[4], "0")
	return "AAI-" + strings.Repeat("0", max(0, 3-len(digits))) + digits
}
