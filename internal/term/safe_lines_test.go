package term

import "testing"

func TestSafeLines_QuotesOnlyALineATerminalActsOn(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"# Title\n\n\tindented\n", "# Title\n\n\tindented\n"},
		{"crlf\r\nfile\r\n", "crlf\r\nfile\r\n"},
		{"mixed\nbreaks\r\nkept", "mixed\nbreaks\r\nkept"},
		{"no final break\r\nlast\r", "no final break\r\nlast\r"},
		{"10\u00a0km, Pride \U0001f3f3\ufe0f\u200d\U0001f308, soft\u00adhyphen, \ufeffmark", "10\u00a0km, Pride \U0001f3f3\ufe0f\u200d\U0001f308, soft\u00adhyphen, \ufeffmark"},
		{"ok\n### n\x1b[2J\nok", "ok\n\"### n\\x1b[2J\"\nok"},
		{"a\rX", `"a\rX"`},
		{"del\x7f", `"del\x7f"`},
		{"c1\u009b31m", `"c1\u009b31m"`},
		{"rtl\u202eabc", `"rtl\u202eabc"`},
		{"isolate\u2066x", `"isolate\u2066x"`},
		{"sep\u2028x", `"sep\u2028x"`},
		{"bad \x9b31m byte", `"bad \x9b31m byte"`},
		{"name\x1b]0;x\x07\r\n", "\"name\\x1b]0;x\\a\"\r\n"},
	} {
		if got := SafeLines(c.in); got != c.want {
			t.Errorf("SafeLines(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
