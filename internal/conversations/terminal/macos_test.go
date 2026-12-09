package terminal

import (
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
