package terminal

import (
	"reflect"
	"strings"
	"testing"
)

// ghosttyTabsOutput is what the Ghostty read printed on Ghostty 1.4.0
// for five single-pane tabs, with the names changed.
const ghosttyTabsOutput = "1\x1f/dev/ttys022\x1fcodex:agnostic\x1e1\x1f/dev/ttys010\x1fclaude:agnostic\x1e1\x1f/dev/ttys024\x1fnotes\x1e1\x1f/dev/ttys025\x1fdocs\x1e1\x1f/dev/ttys001\x1f"

func TestParseTabNames_ReadsEachGhosttyTab(t *testing.T) {
	tabs := parseTabNames(ghosttyTabsOutput +
		"\x1e2\x1f/dev/ttys030\x1f/dev/ttys031\x1fsplit" +
		"\x1e1\x1f/dev/ttys040\x1fa\x1fb" +
		"\x1e1\x1fnot a tty\x1fname" +
		"\x1ex\x1f/dev/ttys041\x1fname" +
		"\x1e")

	want := []TerminalTab{
		{Name: "codex:agnostic", TTYs: []string{"/dev/ttys022"}},
		{Name: "claude:agnostic", TTYs: []string{"/dev/ttys010"}},
		{Name: "notes", TTYs: []string{"/dev/ttys024"}},
		{Name: "docs", TTYs: []string{"/dev/ttys025"}},
		{Name: "", TTYs: []string{"/dev/ttys001"}},
		{Name: "split", TTYs: []string{"/dev/ttys030", "/dev/ttys031"}},
	}
	if !reflect.DeepEqual(tabs, want) {
		t.Errorf("tabs = %+v, want %+v", tabs, want)
	}
	if parseTabNames("") != nil {
		t.Error("no Ghostty window lists no tab")
	}
}

func TestTabNameReadArgs_CarryNoRuntimeValue(t *testing.T) {
	for app, lines := range tabNameReads {
		args, ok := tabNameReadArgs(app)
		if !ok || !reflect.DeepEqual(args, script(lines...)) || args[len(args)-1] != "end run" {
			t.Errorf("%s: args %q end with a value or are not the fixed script", app, args)
		}
		for _, line := range lines {
			if strings.Contains(line, "argv") {
				t.Errorf("%s: the read takes a value from argv: %q", app, line)
			}
		}
		if lines[0] != `if not (application "`+app+`" is running) then return ""` {
			t.Errorf("%s: the read does not first skip an app that is not running: %q", app, lines[0])
		}
	}
	if _, ok := tabNameReadArgs("Terminal"); ok {
		t.Error("Terminal has no read yet")
	}
}

func tab(name string, ttys ...string) TerminalTab { return TerminalTab{Name: name, TTYs: ttys} }
