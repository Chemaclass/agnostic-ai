package term

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPrintable_QuotesOnlyWhatATerminalActsOn(t *testing.T) {
	for in, want := range map[string]string{
		"plain name":   "plain name",
		"café ✓":       "café ✓",
		"a\x1b[2Jb":    `"a\x1b[2Jb"`,
		"a\x7fb":       `"a\x7fb"`,
		"a\u009bb":     `"a\u009bb"`,
		"a\U0000202eb": `"a\u202eb"`,
		"a\U00002028b": `"a\u2028b"`,
		"a\rb":         `"a\rb"`,
	} {
		if got := Printable(in); got != want {
			t.Errorf("Printable(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestPrintableLines_QuotesEachLineThatNeedsItAndKeepsTheRest(t *testing.T) {
	in := "first\nsecond\x1b[2J\n\tthird\twith tabs\nfourth"
	want := "first\n\"second\\x1b[2J\"\n\tthird\twith tabs\nfourth"
	if got := PrintableLines(in); got != want {
		t.Errorf("PrintableLines = %q, want %q", got, want)
	}
	if got := PrintableLines("a\r\nb\r\n"); got != "a\r\nb\r\n" {
		t.Errorf("PrintableLines changed a Windows line break: %q", got)
	}
}

func TestEscapeJSON_KeepsTheValueAndLeavesNoRawControl(t *testing.T) {
	value := map[string]string{"k": "a\x7f\u009b\U0000202e\U00002028\x1b\U00002066b"}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	escaped := EscapeJSON(raw)
	for _, r := range string(escaped) {
		if r == 0x7f || (r >= 0x80 && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			t.Errorf("EscapeJSON left U+%04X in %q", r, escaped)
		}
	}
	var back map[string]string
	if err := json.Unmarshal(escaped, &back); err != nil || back["k"] != value["k"] {
		t.Errorf("EscapeJSON changed the value: %q, %v", back["k"], err)
	}
	if got := string(EscapeJSON([]byte(`{"k":"plain é ✓"}`))); !strings.Contains(got, "plain é ✓") {
		t.Errorf("EscapeJSON changed plain text: %s", got)
	}
}
