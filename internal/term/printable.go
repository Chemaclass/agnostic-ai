package term

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Printable returns s as typed, or quoted when it holds a character a
// terminal would act on instead of print: an escape code, a control
// character, DEL, a bidi override or a line separator.
func Printable(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(s)
	}
	return s
}

// PrintableLines is Printable for text of several lines, such as an error
// message: each line that needs it is quoted alone, so the line breaks and
// the tabs of the text stay. A carriage return before a break stays raw
// only in text that ends with a Windows line break, as text read from a
// file does, whose every break is one and which holds no other control.
// Anywhere else it may come from a name, and is quoted: a message does not
// end with a break.
func PrintableLines(text string) string {
	lines := strings.Split(text, "\n")
	windows := windowsLineBreaks(lines)
	for i, line := range lines {
		body, carriage := line, false
		if windows && i < len(lines)-1 {
			body, carriage = strings.CutSuffix(line, "\r")
		}
		if probe := strings.ReplaceAll(body, "\t", ""); Printable(probe) != probe {
			body = Printable(body)
		}
		if carriage {
			body += "\r"
		}
		lines[i] = body
	}
	return strings.Join(lines, "\n")
}

// windowsLineBreaks reports whether the text of lines ends with a break,
// every break is a Windows one and no line holds another control.
func windowsLineBreaks(lines []string) bool {
	if len(lines) < 2 || lines[len(lines)-1] != "" {
		return false
	}
	for i, line := range lines {
		body, carriage := strings.CutSuffix(line, "\r")
		if i < len(lines)-1 && !carriage {
			return false
		}
		if i == len(lines)-1 {
			body = line
		}
		if probe := strings.ReplaceAll(body, "\t", ""); Printable(probe) != probe {
			return false
		}
	}
	return true
}

// SafeLines quotes each line of text that holds a character a terminal
// acts on: a control other than a tab, DEL, a C1 control, a line or
// paragraph separator, a bidi override or isolate, or a byte that is not
// UTF-8. A carriage return that ends a line stays. Unlike PrintableLines,
// it leaves characters such as a no-break space or an emoji joiner as
// they are, so file text previews as written.
func SafeLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		body, carriage := strings.CutSuffix(line, "\r")
		if actsOnTerminal(body) {
			body = strconv.Quote(body)
		}
		if carriage {
			body += "\r"
		}
		lines[i] = body
	}
	return strings.Join(lines, "\n")
}

func actsOnTerminal(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	return strings.ContainsFunc(s, func(r rune) bool {
		return (r < 0x20 && r != '\t') || r == 0x7f || (r >= 0x80 && r <= 0x9f) ||
			r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
	})
}

// EscapeJSON writes the characters encoding/json leaves raw in a string,
// DEL, the C1 controls and the bidi controls, as \u escapes, so the
// document decodes to the same values and a terminal acts on none of them.
// encoding/json already escapes the C0 controls, U+2028 and U+2029. The
// characters it changes only occur inside strings, so the structure of
// the document is the same.
func EscapeJSON(data []byte) []byte {
	var b strings.Builder
	b.Grow(len(data))
	for _, r := range string(data) {
		if r == 0x7f || (r >= 0x80 && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			_, _ = fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return []byte(b.String())
}
