package terminal

import (
	"context"
	"os"
	"time"
)

// An editor link goes to whichever window is in front, so it waits for
// the folder's window: a moment to bring an open one forward, longer to
// open a new one.
const (
	editorFocusDelay = 1200 * time.Millisecond
	editorOpenDelay  = 5 * time.Second
)

type macLauncher struct{ host Host }

func (l *macLauncher) OpenLink(ctx context.Context, link string) error {
	if err := CheckLink(link, l.host.WebLink); err != nil {
		return err
	}
	_, err := run(ctx, "open", link)
	return err
}

func (l *macLauncher) OpenFolder(ctx context.Context, app, folder string) error {
	delay := editorOpenDelay
	home, _ := os.UserHomeDir()
	if l.host.EditorFolder != nil {
		if window, open := l.host.EditorFolder(app, folder, home); open {
			folder, delay = window, editorFocusDelay
		}
	}
	if _, err := run(ctx, "open", "-a", app, folder); err != nil {
		return err
	}
	select {
	case <-time.After(delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (*macLauncher) ActivateApp(ctx context.Context, app string) error {
	_, err := run(ctx, "open", "-a", app)
	return err
}

// The command and tty reach AppleScript as arguments, never as script text.
var newTerminalScript = []string{
	`tell application "Terminal"`,
	"do script (item 1 of argv)",
	"activate",
	"end tell",
}

// script wraps lines in a handler that reads its values from argv.
func script(lines ...string) []string {
	args := []string{"-e", "on run argv"}
	for _, line := range lines {
		args = append(args, "-e", line)
	}
	return append(args, "-e", "end run")
}

// tabScripts hold, per app, the lines that find the tab whose tty is
// item 1 of argv as t, select it, and close the blocks they opened.
var tabScripts = map[string]struct{ open, match, close []string }{
	"Terminal": {
		open:  []string{`tell application "Terminal"`, "repeat with w in windows", "repeat with t in tabs of w", "if tty of t is (item 1 of argv) then"},
		match: []string{"set selected of t to true", "set index of w to 1"},
		close: []string{"end if", "end repeat", "end repeat", "end tell"},
	},
	"Ghostty": {
		open:  []string{`tell application "Ghostty"`, "repeat with t in terminals", "if tty of t is (item 1 of argv) then"},
		match: []string{"focus t"},
		close: []string{"end if", "end repeat", "end tell"},
	},
	"iTerm": {
		open:  []string{`tell application "iTerm"`, "repeat with w in windows", "repeat with k in tabs of w", "repeat with t in sessions of k", "if tty of t is (item 1 of argv) then"},
		match: []string{"select t", "select k", "select w"},
		close: []string{"end if", "end repeat", "end repeat", "end repeat", "end tell"},
	},
}

// titleTabLines name the tab whose terminal's tty is item 1 of argv
// after item 2. Ghostty names a tab, not the terminal inside it; iTerm2
// names the session in the pane.
var titleTabLines = map[string][]string{
	"Terminal": {
		`tell application "Terminal"`,
		"repeat with w in windows",
		"repeat with t in tabs of w",
		"if tty of t is (item 1 of argv) then",
		"set custom title of t to (item 2 of argv)",
		`return "ok"`,
		"end if",
		"end repeat",
		"end repeat",
		"end tell",
		`return "missing"`,
	},
	"Ghostty": {
		`tell application "Ghostty"`,
		"repeat with w in windows",
		"repeat with k in tabs of w",
		"repeat with t in terminals of k",
		"if tty of t is (item 1 of argv) then",
		"set name override of k to (item 2 of argv)",
		`return "ok"`,
		"end if",
		"end repeat",
		"end repeat",
		"end repeat",
		"end tell",
		`return "missing"`,
	},
	"iTerm": {
		`tell application "iTerm"`,
		"repeat with w in windows",
		"repeat with k in tabs of w",
		"repeat with t in sessions of k",
		"if tty of t is (item 1 of argv) then",
		"set name of t to (item 2 of argv)",
		`return "ok"`,
		"end if",
		"end repeat",
		"end repeat",
		"end repeat",
		"end tell",
		`return "missing"`,
	},
}

func titleTabArgs(app, tty, title string) []string {
	return append(script(titleTabLines[app]...), tty, title)
}

func focusTabArgs(app, tty string) []string {
	tabs := tabScripts[app]
	lines := append(append([]string{}, tabs.open...), tabs.match...)
	lines = append(lines, "activate", `return "ok"`)
	lines = append(lines, tabs.close...)
	lines = append(lines, `return "missing"`)
	return append(script(lines...), tty)
}

// newTabLines open a tab that runs item 1 of argv, in the front window
// or, with none open, in a new one.
var newTabLines = map[string][]string{
	"Terminal": {
		`tell application "Terminal"`,
		"do script in new tab (item 1 of argv)",
		"activate",
		"end tell",
	},
	"Ghostty": {
		`tell application "Ghostty"`,
		"if (count of windows) is 0 then",
		"set k to selected tab of (new window)",
		"else",
		"set k to new tab in front window",
		"end if",
		"set t to focused terminal of k",
		"input text (item 1 of argv) to t",
		`send key "enter" to t`,
		"focus t",
		"activate",
		"end tell",
	},
	"iTerm": {
		`tell application "iTerm"`,
		"if (count of windows) is 0 then",
		"set w to (create window with default profile)",
		"else",
		"set w to current window",
		"tell w to create tab with default profile",
		"end if",
		"tell current session of w to write text (item 1 of argv)",
		"activate",
		"end tell",
	},
}

// typeInTabLines type item 2 of argv into the terminal whose tty is
// item 1 of argv. Ghostty takes it as a paste, so a program that asks
// for bracketed paste gets every line in one paste. iTerm2 types it, so
// the script wraps it in the bracketed paste markers itself; every tool
// typed into asks for bracketed paste. Terminal has no such
// command (do script presses Enter), so it pastes the clipboard with
// Cmd+V, only once the tab is selected in the front window. Item 3 is
// "set" to put the text on the clipboard first, else the clipboard must
// already hold it. The delay lets go of the keys that asked for the send,
// which would otherwise turn Cmd+V into another shortcut.
var typeInTabLines = map[string][]string{
	"Terminal": {
		`tell application "Terminal"`,
		"repeat with w in windows",
		"repeat with t in tabs of w",
		"if tty of t is (item 1 of argv) then",
		"set selected of t to true",
		"set index of w to 1",
		"activate",
		"delay 0.3",
		"repeat 20 times",
		"if frontmost then exit repeat",
		"delay 0.05",
		"end repeat",
		`if not frontmost then return "behind"`,
		`if tty of selected tab of front window is not (item 1 of argv) then return "behind"`,
		`if (item 3 of argv) is "set" then`,
		"tell current application to set the clipboard to (item 2 of argv)",
		"else",
		"try",
		"tell current application to set copied to (the clipboard as text)",
		"on error",
		`return "changed"`,
		"end try",
		"considering case",
		`if copied is not (item 2 of argv) then return "changed"`,
		"end considering",
		"end if",
		`tell application "System Events" to keystroke "v" using command down`,
		`return "ok"`,
		"end if",
		"end repeat",
		"end repeat",
		"end tell",
		`return "missing"`,
	},
	"Ghostty": {
		`tell application "Ghostty"`,
		"repeat with t in terminals",
		"if tty of t is (item 1 of argv) then",
		"input text (item 2 of argv) to t",
		"focus t",
		"activate",
		`return "ok"`,
		"end if",
		"end repeat",
		"end tell",
		`return "missing"`,
	},
	"iTerm": {
		`tell application "iTerm"`,
		"repeat with w in windows",
		"repeat with k in tabs of w",
		"repeat with t in sessions of k",
		"if tty of t is (item 1 of argv) then",
		`tell t to write text ((character id 27) & "[200~" & (item 2 of argv) & (character id 27) & "[201~") without newline`,
		"select t",
		"select k",
		"select w",
		"activate",
		`return "ok"`,
		"end if",
		"end repeat",
		"end repeat",
		"end repeat",
		"end tell",
		`return "missing"`,
	},
}

func typeInTabArgs(app, tty, text string, setClipboard bool) []string {
	clipboard := "check"
	if setClipboard {
		clipboard = "set"
	}
	return append(script(typeInTabLines[app]...), tty, text, clipboard)
}

func runInNewTabArgs(app, command string) []string {
	return append(script(newTabLines[app]...), command)
}

func newTerminalArgs(command string) []string {
	return append(script(newTerminalScript...), command)
}

func (*macLauncher) RunInNewTerminal(ctx context.Context, command string) error {
	_, err := run(ctx, "osascript", newTerminalArgs(command)...)
	return err
}

func (l *macLauncher) FocusTab(ctx context.Context, app, tty string) (bool, error) {
	if driver := l.host.bindCommand(commandTabs[app]); driver != nil {
		return driver.focus(ctx, tty)
	}
	// Konsole is driven only on Linux; elsewhere it comes forward as an
	// app without its command does.
	if _, ok := tabScripts[app]; !ok {
		return false, ErrNoTabCommand
	}
	out, err := run(ctx, "osascript", focusTabArgs(app, tty)...)
	if err != nil {
		return false, err
	}
	return out == "ok", nil
}

func (l *macLauncher) TitleTab(ctx context.Context, app, tty, title string) (bool, error) {
	if driver := l.host.bindCommand(commandTabs[app]); driver != nil {
		return driver.title(ctx, tty, title)
	}
	if _, ok := titleTabLines[app]; !ok {
		return false, ErrNotHere
	}
	out, err := run(ctx, "osascript", titleTabArgs(app, tty, title)...)
	if err != nil {
		return false, err
	}
	return out == "ok", nil
}

func (l *macLauncher) ReadTabNames(ctx context.Context, app string) ([]TerminalTab, error) {
	if driver, ok := l.host.tabNameReader(commandTabs[app]); ok {
		return driver.readTabNames(ctx)
	}
	args, ok := tabNameReadArgs(app)
	if !ok {
		return nil, ErrNotHere
	}
	out, err := run(ctx, "osascript", args...)
	if err != nil {
		return nil, err
	}
	return parseTabNames(out), nil
}

func (l *macLauncher) TypeInTab(ctx context.Context, app, tty, text string, setClipboard bool) (bool, error) {
	if driver := l.host.bindCommand(commandTabs[app]); driver != nil {
		return driver.typeIn(ctx, tty, text)
	}
	if _, ok := typeInTabLines[app]; !ok {
		return false, ErrNotHere
	}
	out, err := run(ctx, "osascript", typeInTabArgs(app, tty, text, setClipboard)...)
	switch {
	case err != nil:
		return false, err
	case out == "behind":
		return false, ErrNotInFront
	case out == "changed":
		return false, ErrClipboardChanged
	default:
		return out == "ok", nil
	}
}

func (l *macLauncher) RunInNewTab(ctx context.Context, app, command string) error {
	if driver := l.host.bindCommand(commandTabs[app]); driver != nil {
		return driver.newTab(ctx, command)
	}
	if _, ok := newTabLines[app]; !ok {
		return ErrNoTabCommand
	}
	_, err := run(ctx, "osascript", runInNewTabArgs(app, command)...)
	return err
}

func (*macLauncher) ShowTmuxPane(ctx context.Context, server int, tty string) (int, error) {
	return tmuxServers{run: run, path: tmuxPath, sockets: tmuxSockets}.show(ctx, server, tty)
}
