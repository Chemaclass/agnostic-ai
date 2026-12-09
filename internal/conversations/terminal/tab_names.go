package terminal

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// TerminalTab is one tab of a terminal app: the name the person gave
// it, empty when none, and one tty per pane, empty when unavailable.
type TerminalTab struct {
	Name string
	TTYs []string
}

// tabNameReads hold, per app, the AppleScript that lists every tab as
// one row: its pane count, the tty of each pane, then the tab's own
// name override, split by unit separators, with rows split by record
// separators. It skips the read when the app is not running, and takes
// no value from argv.
var tabNameReads = map[string][]string{
	"Ghostty": {
		`if not (application "Ghostty" is running) then return ""`,
		"set rows to {}",
		`tell application "Ghostty"`,
		"repeat with w in windows",
		"repeat with k in tabs of w",
		"set ts to terminals of k",
		"set row to (count of ts) as text",
		"repeat with t in ts",
		"set y to tty of t",
		"if y is missing value then set y to \"\"",
		"set row to row & (character id 31) & y",
		"end repeat",
		"set o to name override of k",
		"if o is missing value then set o to \"\"",
		`if (o contains (character id 30)) or (o contains (character id 31)) then set o to ""`,
		"set row to row & (character id 31) & o",
		"set end of rows to row",
		"end repeat",
		"end repeat",
		"end tell",
		"set AppleScript's text item delimiters to (character id 30)",
		"if (count of rows) is 0 then return \"\"",
		"return (rows as text) & (character id 30)",
	},
}

// noTabNameRead are the tab apps whose tab names are not read yet, and
// why. Their tabs still take the name the person gives a chat.
var noTabNameRead = map[string]string{
	"Terminal": "a manual rename and a title the shell sets are not yet told apart on a real host",
	"iTerm":    "which of the tab title and the session name a manual rename changes is not yet checked on a real host",
	"Konsole":  "a manual rename cannot yet be told apart from the tab title format",
}

// parseTabNames reads the rows a tabNameReads script prints. A row
// whose fields do not add up, such as one whose name holds a
// separator, or that names something other than a device, is left out.
func parseTabNames(out string) []TerminalTab {
	var tabs []TerminalTab
	for row := range strings.SplitSeq(out, "\x1e") {
		fields := strings.Split(row, "\x1f")
		panes, err := strconv.Atoi(fields[0])
		if err != nil || panes < 1 || len(fields) != panes+2 {
			continue
		}
		ttys := fields[1 : panes+1]
		if slices.ContainsFunc(ttys, func(tty string) bool { return !strings.HasPrefix(tty, "/dev/") }) {
			continue
		}
		tabs = append(tabs, TerminalTab{Name: fields[panes+1], TTYs: slices.Clone(ttys)})
	}
	return tabs
}

func CanReadTabNames(app, goos string) bool {
	if _, ok := tabNameReads[app]; ok {
		return true
	}
	_, ok := commandTabNameReader(app, goos)
	return ok
}

func tabNameReadArgs(app string) ([]string, bool) {
	read, ok := tabNameReads[app]
	if !ok {
		return nil, false
	}
	return script(read...), true
}

// TabNameReadTimeout bounds one look at an app's tabs. An unanswered
// Automation prompt would otherwise hold it for the full launcher timeout.
const TabNameReadTimeout = 3 * time.Second
