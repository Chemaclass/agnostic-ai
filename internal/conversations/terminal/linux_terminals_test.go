package terminal

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestIsKitty_TheLinuxProgramToo(t *testing.T) {
	for command, want := range map[string]bool{
		"/Applications/kitty.app/Contents/MacOS/kitty": true,
		"kitty -e bash":                  true,
		"/usr/bin/kitty":                 true,
		"/usr/bin/kitten @ ls":           false,
		"/Applications/kitty.app/x/bash": false,
	} {
		if got := isKitty(command); got != want {
			t.Errorf("%q: got %v", command, got)
		}
	}
}

func TestWezTerm_WithoutAnAppToRaiseSaysTheWindowMayBeBehind(t *testing.T) {
	var ran []string
	tab := weztermTab{
		run: func(_ context.Context, name string, args ...string) (string, error) {
			ran = append(ran, name+" "+args[2])
			if args[2] == "list" {
				return `[{"pane_id": 4, "tty_name": "/dev/pts/2"}]`, nil
			}
			return "", nil
		},
		path:      func() (string, error) { return "wezterm", nil },
		noRaising: true,
	}

	ok, err := tab.focus(context.Background(), "pts/2")

	if !ok || !errors.Is(err, ErrNotInFront) {
		t.Errorf("ok %v, err %v; want the tab selected and errNotInFront", ok, err)
	}
	if want := []string{"wezterm list", "wezterm activate-pane"}; !slices.Equal(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
}

func TestLinuxDrivers_TypeAndOpenTabsWithoutRaising(t *testing.T) {
	wezList := `[{"pane_id": 4, "tty_name": "/dev/pts/2"}]`
	weztermCommands := &fakeCommands{out: map[string]string{"wezterm cli --no-auto-start list": wezList, "wezterm cli --no-auto-start spawn": "5"}}
	wezterm := testWezTerm(weztermCommands)
	wezterm.noRaising = true
	kittyCommands := &fakeCommands{out: map[string]string{"kitty @ --to unix:/tmp/kitty-900 ls": kittyLs, "kitty @ --to unix:/tmp/kitty-900 launch": "7"}}
	kitty := testKitty(kittyCommands)
	kitty.noRaising = true

	for name, driver := range map[string]commandTab{"WezTerm": wezterm, "kitty": kitty} {
		tty := map[string]string{"WezTerm": "/dev/pts/2", "kitty": "/dev/ttys041"}[name]
		if ok, err := driver.typeIn(context.Background(), tty, "hello"); !ok || err != nil {
			t.Errorf("%s typeIn: ok %v err %v", name, ok, err)
		}
		if err := driver.newTab(context.Background(), "claude --resume x"); err != nil {
			t.Errorf("%s newTab: %v", name, err)
		}
	}
	for _, commands := range []*fakeCommands{weztermCommands, kittyCommands} {
		sent := false
		for i, call := range commands.calls {
			if strings.HasPrefix(call, "open ") {
				t.Errorf("raised the window on Linux: %q", call)
			}
			if strings.Contains(call, "send-text") && (strings.Contains(call, "hello") || commands.inputs[i] == "hello") {
				sent = true
			}
		}
		if !sent {
			t.Errorf("text not sent: %q", commands.calls)
		}
	}
}

func TestKitty_ANewTabGoesToAKittyThatListens(t *testing.T) {
	commands := &fakeCommands{out: map[string]string{"kitty @ --to unix:/tmp/kitty-950 launch": "7"}}
	kitty := testKitty(commands, "/tmp/kitty-950")
	kitty.table = func() ([]Process, error) {
		return []Process{
			{PID: 940, PPID: 1, Command: "kitty"},
			{PID: 950, PPID: 1, Command: "kitty"},
		}, nil
	}

	if err := kitty.newTab(context.Background(), "claude"); err != nil || !strings.HasPrefix(commands.calls[0], "kitty @ --to unix:/tmp/kitty-950 launch") {
		t.Errorf("err %v calls %q", err, commands.calls)
	}
}
