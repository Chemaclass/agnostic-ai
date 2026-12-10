package textedit

import "strings"

// SplitLines splits body on '\n' without consuming the trailing newline.
// A body ending in '\n' yields an empty final entry which the join step
// converts back into a trailing newline, preserving line counts.
func SplitLines(s string) []string {
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}

// IsTopLevelKeyLine reports whether line opens the top-level key, plain
// or quoted, as YAML allows.
func IsTopLevelKeyLine(line, key string) bool {
	for _, spelled := range []string{key, "'" + key + "'", `"` + key + `"`} {
		if rest, ok := strings.CutPrefix(line, spelled); ok && strings.HasPrefix(strings.TrimLeft(rest, " \t"), ":") {
			return true
		}
	}
	return false
}
