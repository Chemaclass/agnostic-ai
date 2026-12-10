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

// parseTabNames reads the rows a tab name script prints. A row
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
	if lookupApp(app).readNames != nil {
		return true
	}
	_, ok := commandTabNameReader(app, goos)
	return ok
}

func tabNameReadArgs(app string) ([]string, bool) {
	read := lookupApp(app).readNames
	if read == nil {
		return nil, false
	}
	return script(read...), true
}

// TabNameReadTimeout bounds one look at an app's tabs. An unanswered
// Automation prompt would otherwise hold it for the full launcher timeout.
const TabNameReadTimeout = 3 * time.Second
