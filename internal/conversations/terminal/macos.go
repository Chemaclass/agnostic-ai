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

func titleTabArgs(app, tty, title string) []string {
	return append(script(lookupApp(app).title...), tty, title)
}

func focusTabArgs(app, tty string) []string {
	tabs := lookupApp(app).focus
	lines := append(append([]string{}, tabs.open...), tabs.match...)
	lines = append(lines, "activate", `return "ok"`)
	lines = append(lines, tabs.close...)
	lines = append(lines, `return "missing"`)
	return append(script(lines...), tty)
}

func typeInTabArgs(app, tty, text string, setClipboard bool) []string {
	clipboard := "check"
	if setClipboard {
		clipboard = "set"
	}
	return append(script(lookupApp(app).typeIn...), tty, text, clipboard)
}

func runInNewTabArgs(app, command string) []string {
	return append(script(lookupApp(app).newTab...), command)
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
	if lookupApp(app).focus.open == nil {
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
	if lookupApp(app).title == nil {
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
	if lookupApp(app).typeIn == nil {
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
	if lookupApp(app).newTab == nil {
		return ErrNoTabCommand
	}
	_, err := run(ctx, "osascript", runInNewTabArgs(app, command)...)
	return err
}

func (*macLauncher) ShowTmuxPane(ctx context.Context, server int, tty string) (int, error) {
	return tmuxServers{run: run, path: tmuxPath, sockets: tmuxSockets}.show(ctx, server, tty)
}
