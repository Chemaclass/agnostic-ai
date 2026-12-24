package terminal

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestTypeInTabArgs_PassTheTextAsAnArgument(t *testing.T) {
	text := "one\ntwo\"; do shell script \"echo hacked"
	for _, app := range []string{"Ghostty", "Terminal", "iTerm"} {
		args := typeInTabArgs(app, "/dev/ttys004", text, false)
		if args[len(args)-3] != "/dev/ttys004" || args[len(args)-2] != text {
			t.Errorf("%s: tty and text must be the arguments, actual %q", app, args[len(args)-3:])
		}
		script := strings.Join(args[:len(args)-3], "\n")
		if strings.Contains(script, "hacked") {
			t.Errorf("%s: the text leaked into the script", app)
		}
		if strings.Contains(script, `send key "enter"`) || strings.Contains(script, "do script") || strings.Contains(script, "write text") && !strings.Contains(script, "without newline") {
			t.Errorf("%s: the script must never press Enter:\n%s", app, script)
		}
	}
}

func TestTypeInTabArgs_ITermGetsTheTextAsOnePaste(t *testing.T) {
	script := strings.Join(typeInTabArgs("iTerm", "/dev/ttys004", "one\ntwo", false), "\n")
	if !strings.Contains(script, `tell t to write text ((character id 27) & "[200~" & (item 2 of argv) & (character id 27) & "[201~") without newline`) {
		t.Errorf("iTerm types each line, so the text must go in as a bracketed paste:\n%s", script)
	}
}

func TestTypeInTabLines_TerminalSetsTheClipboardOnlyOnceTheTabIsInFront(t *testing.T) {
	lines := strings.Join(typeInTabLines["Terminal"], "\n")
	behind := strings.LastIndex(lines, `return "behind"`)
	set := strings.Index(lines, "set the clipboard to (item 2 of argv)")
	check := strings.Index(lines, `return "changed"`)
	paste := strings.Index(lines, "keystroke")
	if set < behind || check < behind || paste < set || paste < check {
		t.Fatalf("Terminal's script must set or check the clipboard only after the tab is in front, then paste:\n%s", lines)
	}
	if !strings.Contains(lines[behind:set], `if (item 3 of argv) is "set" then`) {
		t.Errorf("Terminal's script must set the clipboard only when asked:\n%s", lines)
	}
	if activate := strings.Index(lines, "activate"); !strings.Contains(lines[activate:strings.Index(lines, "if frontmost")], "delay 0.3") {
		t.Errorf("Terminal's script must wait for the send keys to be let go before it pastes:\n%s", lines)
	}
}

func TestTypeInTabLines_TerminalAsksForSystemEventsWithAHarmlessEvent(t *testing.T) {
	want := []string{"try", `tell application "System Events" to count processes`, "on error number -1743", `return "refused"`, "end try"}
	if first := typeInTabLines["Terminal"][:len(want)]; !slices.Equal(first, want) {
		t.Errorf("Terminal's script starts with %q; want %q: macOS delivers the first event after a late answer, when the script and its checks are gone", first, want)
	}
}

func TestTypeInTabArgs_SayWhetherToSetTheClipboard(t *testing.T) {
	if args := typeInTabArgs("Terminal", "/dev/ttys018", "hi", true); args[len(args)-1] != "set" {
		t.Errorf("args end %q, want set", args[len(args)-1])
	}
	if args := typeInTabArgs("Terminal", "/dev/ttys018", "hi", false); args[len(args)-1] != "check" {
		t.Errorf("args end %q, want check", args[len(args)-1])
	}
}

func TestTypedIn_SaysWhatKeptTheTextOut(t *testing.T) {
	for answer, tc := range map[string]struct {
		sent bool
		err  error
	}{
		"ok":      {sent: true},
		"missing": {},
		"behind":  {err: ErrNotInFront},
		"changed": {err: ErrClipboardChanged},
		"refused": {err: ErrSystemEventsDenied},
	} {
		if sent, err := typedIn(answer); sent != tc.sent || !errors.Is(err, tc.err) {
			t.Errorf("answer %q: %v, %v; want %v, %v", answer, sent, err, tc.sent, tc.err)
		}
	}
}
