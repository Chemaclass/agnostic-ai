package terminal

import (
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestOsascriptArgs_KeepEveryValueOutOfTheScript(t *testing.T) {
	hostile := "cd '/tmp/a\"b' && echo \"quoted\"\nrm -rf ~"
	cases := map[string][]string{"new terminal": newTerminalArgs(hostile)}
	for _, app := range []string{"Terminal", "Ghostty", "iTerm"} {
		cases["focus "+app] = focusTabArgs(app, hostile)
		cases["new tab "+app] = runInNewTabArgs(app, hostile)
		cases["title "+app] = titleTabArgs(app, "/dev/ttys004", hostile)
	}
	for name, args := range cases {
		if len(args) < 3 || args[0] != "-e" || args[1] != "on run argv" {
			t.Errorf("%s: the script must read argv, actual %q", name, args)
			continue
		}
		if args[len(args)-1] != hostile {
			t.Errorf("%s: the value must be the last argument, actual %q", name, args[len(args)-1])
		}
		for _, arg := range args[:len(args)-1] {
			if strings.Contains(arg, "echo") {
				t.Errorf("%s: the value leaked into the script text: %q", name, arg)
			}
		}
	}
}

func TestTabApps_HaveEveryScript(t *testing.T) {
	for app := range tabApps {
		read := CanReadTabNames(app, "darwin")
		_, noRead := noTabNameRead[app]
		if read == noRead {
			t.Errorf("%s: a tab name read %v, an explicit no read %v; want exactly one", app, read, noRead)
		}
		if _, ok := commandTabs[app]; ok {
			continue
		}
		if _, ok := linuxCommandTabs[app]; ok {
			continue
		}
		_, focus := tabScripts[app]
		_, title := titleTabLines[app]
		_, newTab := newTabLines[app]
		_, typeIn := typeInTabLines[app]
		if !focus || !title || !newTab || !typeIn {
			t.Errorf("%s: focus %v, title %v, new tab %v, type %v", app, focus, title, newTab, typeIn)
		}
	}
}

func TestSupportsPrompt_RequiresMacOSAndGhostty(t *testing.T) {
	if SupportsPrompt("Ghostty") != (runtime.GOOS == "darwin") {
		t.Errorf("unexpected Ghostty submission support on %s", runtime.GOOS)
	}
	for _, app := range []string{"Terminal", "iTerm", "kitty", ""} {
		if SupportsPrompt(app) {
			t.Errorf("%q cannot target both the terminal and foreground process", app)
		}
	}
}

func TestSubmitPrompt_PastesThroughStdinAndChecksTheSameTerminalBeforeEnter(t *testing.T) {
	const prompt = "Review \"quoted\" text\nCheck\tthe café."
	commands := fakeCommands{out: map[string]string{"/usr/bin/osascript": "ok"}}
	sent, err := submitPrompt(t.Context(), "/dev/ttys004", prompt, 123, commands.runInput)
	if !sent || err != nil || len(commands.calls) != 1 {
		t.Fatalf("sent %v, error %v, calls %d", sent, err, len(commands.calls))
	}
	call := commands.calls[0]
	if commands.inputs[0] != prompt || strings.Contains(call, "quoted") || !strings.HasSuffix(call, " /dev/ttys004 123") {
		t.Errorf("expected prompt only on stdin and terminal and PID as arguments: %q", call)
	}
	before, after, pasted := strings.Cut(call, "input text promptText to t")
	check, _, submitted := strings.Cut(after, `send key "enter" to t`)
	if !pasted || !submitted || !strings.Contains(before, "tty of t is targetTTY and pid of t is targetPID") ||
		!strings.Contains(check, "id of t is not surfaceID or tty of t is not targetTTY or pid of t is not targetPID") {
		t.Errorf("the paste and Enter need separate checks: %s", call)
	}
	for _, unsafe := range []string{"System Events", "clipboard", "activate", "focus t", "do shell script"} {
		if strings.Contains(call, unsafe) {
			t.Errorf("unexpected %q in prompt script", unsafe)
		}
	}
}

func TestSubmitPrompt_RejectsInvalidTargetsAndControlSequences(t *testing.T) {
	var commands fakeCommands
	for _, tc := range []struct {
		tty  string
		pid  int
		text string
	}{
		{"", 123, "hello"},
		{"/dev/ttys004", 0, "hello"},
		{"/dev/ttys004", 123, " \n\t "},
		{"/dev/ttys004", 123, "one\rtwo"},
		{"/dev/ttys004", 123, "one\x1b[201~two"},
		{"/dev/ttys004", 123, "one\U0000009btwo"},
		{"/dev/ttys004", 123, strings.Repeat("x", MaxSendBytes+1)},
	} {
		if sent, err := submitPrompt(t.Context(), tc.tty, tc.text, tc.pid, commands.runInput); sent || err != nil {
			t.Errorf("invalid prompt: sent %v, error %v", sent, err)
		}
	}
	if len(commands.calls) != 0 {
		t.Errorf("invalid prompts triggered %d terminal calls", len(commands.calls))
	}
}

func TestSubmitPrompt_OnlyMissingIsSafeToRetry(t *testing.T) {
	for _, tc := range []struct {
		out string
		err error
	}{
		{"missing", nil},
		{"changed", nil},
		{"", nil},
		{"", errors.New("diagnostic including private prompt")},
	} {
		commands := fakeCommands{out: map[string]string{"": tc.out}}
		if tc.err != nil {
			commands.errs = map[string]error{"": tc.err}
		}
		sent, err := submitPrompt(t.Context(), "/dev/ttys004", "private prompt", 123, commands.runInput)
		if sent || (err == nil) != (tc.out == "missing") || err != nil && strings.Contains(err.Error(), "private prompt") {
			t.Errorf("reply %q, sent %v, error %v", tc.out, sent, err)
		}
	}
}
