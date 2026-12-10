package textedit

import "strings"

// SplitLines trims trailing newlines before splitting the text into lines.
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
