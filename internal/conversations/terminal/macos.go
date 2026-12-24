package terminal

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/chemaclass/agnostic-ai/internal/macos"
)

// An editor link goes to whichever window is in front, so it waits for
// the folder's window: a moment to bring an open one forward, longer to
// open a new one.
const (
	editorFocusDelay = 1200 * time.Millisecond
	editorOpenDelay  = 5 * time.Second
)

type macLauncher struct {
	host Host
	// command runs open for OpenFolder and ActivateApp; nil runs it.
	command func(ctx context.Context, name string, args ...string) (string, error)
}

func (l *macLauncher) open(ctx context.Context, args ...string) error {
	command := l.command
	if command == nil {
		command = run
	}
	_, err := command(ctx, "open", args...)
	return err
}

func (l *macLauncher) OpenLink(ctx context.Context, link string) error {
	if err := CheckLink(link, l.host.WebLink); err != nil {
		return err
	}
	_, err := run(ctx, "open", link)
	return err
}

func (l *macLauncher) OpenFolder(ctx context.Context, app, folder string) error {
	home, _ := os.UserHomeDir()
	folder, delay, err := editorTarget(l.host, app, folder, home)
	if errors.Is(err, ErrNoProjectWindow) {
		if err := l.ActivateApp(ctx, app); err != nil {
			return err
		}
		return ErrNoProjectWindow
	}
	if err := l.open(ctx, "-a", app, folder); err != nil {
		return err
	}
	if delay == 0 {
		return nil
	}
	select {
	case <-time.After(delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// editorTarget picks the folder to open in an editor app and how long
// its window takes to come forward: the folder of the window that shows
// folder, or folder itself in a new window. A JetBrains IDE gets only a
// folder it has open, or ErrNoProjectWindow, and no wait: no editor
// link follows into its window.
func editorTarget(host Host, app, folder, home string) (string, time.Duration, error) {
	jetBrains := JetBrainsIDE(app)
	if host.EditorFolder != nil {
		if window, open := host.EditorFolder(app, folder, home); open {
			if jetBrains {
				return window, 0, nil
			}
			return window, editorFocusDelay, nil
		}
	}
	if jetBrains {
		return "", 0, ErrNoProjectWindow
	}
	return folder, editorOpenDelay, nil
}

func (l *macLauncher) ActivateApp(ctx context.Context, app string) error {
	return l.open(ctx, "-a", app)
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
	if err != nil {
		return false, err
	}
	return typedIn(out, macos.Version())
}

// typedIn reads the answer of a typeIn script on this version of macOS.
func typedIn(answer, version string) (bool, error) {
	switch answer {
	case "behind":
		return false, ErrNotInFront
	case "changed":
		return false, ErrClipboardChanged
	case "refused":
		return false, ErrSystemEventsDenied
	case "unread":
		if macos.AllowsEachApp(version) {
			return false, ErrPasteDropped
		}
		return true, nil
	default:
		return answer == "ok", nil
	}
}

func SupportsPrompt(app string) bool {
	return runtime.GOOS == "darwin" && app == "Ghostty"
}

// Ghostty pastes into a specific terminal. Check the foreground group again
// before Enter in case the agent exited and handed its terminal to a shell.
const submitPromptScript = `use framework "Foundation"
on run argv
set targetTTY to item 1 of argv
set targetPID to (item 2 of argv) as integer
set sourceData to current application's NSFileHandle's fileHandleWithStandardInput()'s readDataToEndOfFile()
set promptText to (current application's NSString's alloc()'s initWithData:sourceData encoding:(current application's NSUTF8StringEncoding)) as text
if not (application "Ghostty" is running) then return "missing"
tell application "Ghostty"
    repeat with t in terminals
        if tty of t is targetTTY and pid of t is targetPID then
            set surfaceID to id of t
            input text promptText to t
            if id of t is not surfaceID or tty of t is not targetTTY or pid of t is not targetPID then return "changed"
            send key "enter" to t
            return "ok"
        end if
    end repeat
end tell
return "missing"
end run`

func (*macLauncher) SubmitPrompt(ctx context.Context, app, tty, text string, pid int) (bool, error) {
	if !SupportsPrompt(app) {
		return false, nil
	}
	return submitPrompt(ctx, tty, text, pid, runInput)
}

func submitPrompt(ctx context.Context, tty, text string, pid int, run func(context.Context, string, string, ...string) (string, error)) (bool, error) {
	if pid <= 1 || !strings.HasPrefix(tty, "/dev/") || len(text) > MaxSendBytes || !utf8.ValidString(text) || strings.TrimSpace(text) == "" {
		return false, nil
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false, nil
		}
	}
	out, err := run(ctx, text, "/usr/bin/osascript", "-e", submitPromptScript, tty, strconv.Itoa(pid))
	switch {
	case errors.Is(err, ErrAutomationDenied):
		return false, ErrAutomationDenied
	case err == nil && out == "ok":
		return true, nil
	case err == nil && out == "missing":
		return false, nil
	default:
		return false, errors.New("could not confirm whether Ghostty submitted the prompt")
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
