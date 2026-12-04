package shellquote

import "strings"

func POSIX(s string) string {
	return "'" + EscapePOSIXSingleQuoted(s) + "'"
}

// EscapePOSIXSingleQuoted escapes text that will sit between existing single quotes.
func EscapePOSIXSingleQuoted(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}
