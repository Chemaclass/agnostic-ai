package shellquote

import "testing"

func TestPOSIXQuotesOneWord(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		quoted  string
		escaped string
	}{
		{name: "empty", quoted: "''"},
		{name: "space", input: "two words", quoted: "'two words'", escaped: "two words"},
		{name: "apostrophe", input: "O'Neil", quoted: `'O'\''Neil'`, escaped: `O'\''Neil`},
		{name: "newline", input: "first\nsecond", quoted: "'first\nsecond'", escaped: "first\nsecond"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := POSIX(tc.input); got != tc.quoted {
				t.Errorf("POSIX(%q) = %q, want %q", tc.input, got, tc.quoted)
			}
			if got := EscapePOSIXSingleQuoted(tc.input); got != tc.escaped {
				t.Errorf("EscapePOSIXSingleQuoted(%q) = %q, want %q", tc.input, got, tc.escaped)
			}
		})
	}
}
