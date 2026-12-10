// Package english holds English word forms for messages.
package english

func Plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
