package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Launcher runs what reopens a conversation.
type Launcher interface {
	// OpenLink hands a URL to the app registered for its scheme.
	OpenLink(ctx context.Context, link string) error
	// OpenFolder opens folder in an editor app, which brings the window
	// that already holds it to the front, and returns once it had a
	// moment to get there. app is the editor's name, or for a JetBrains
	// IDE the path of the bundle that runs it.
	OpenFolder(ctx context.Context, app, folder string) error
	// ActivateApp brings an app, by name or bundle path, to the front.
	ActivateApp(ctx context.Context, app string) error
	// RunInNewTerminal opens a Terminal window that runs command.
	RunInNewTerminal(ctx context.Context, command string) error
	// FocusTab selects the tab of app that shows tty and brings its
	// window to the front; ok is false when no tab shows that tty.
	FocusTab(ctx context.Context, app, tty string) (ok bool, err error)
	// RunInNewTab opens a tab of app that runs command.
	RunInNewTab(ctx context.Context, app, command string) error
	// TitleTab names the tab of app that shows tty; ok is false when no
	// tab shows that tty.
	TitleTab(ctx context.Context, app, tty, title string) (ok bool, err error)
	// ReadTabNames lists every tab of app with the name the person gave
	// it and the ttys of its panes, in one look.
	ReadTabNames(ctx context.Context, app string) ([]TerminalTab, error)
	// TypeInTab types text into the tab of app that shows tty, without
	// pressing Enter, and brings it to the front; ok is false when no
	// tab shows that tty. An app that pastes from the clipboard puts
	// text there first only when setClipboard is true; otherwise it
	// pastes only when the clipboard holds exactly text.
	TypeInTab(ctx context.Context, app, tty, text string, setClipboard bool) (ok bool, err error)
	// ShowTmuxPane selects the pane on tty of the tmux server with pid
	// server in its window, and returns the pid of the tmux client that
	// shows it, or 0 when none does. It never moves a client to another
	// session.
	ShowTmuxPane(ctx context.Context, server int, tty string) (client int, err error)
}

// ErrNotHere means this OS has no supported way to run the route.
var ErrNotHere = errors.New("not supported on this system")

// ErrNoProjectWindow says an editor came forward without a window
// chosen: none of a JetBrains IDE's open projects alone holds the
// folder, and any other folder would open as a new project window.
var ErrNoProjectWindow = errors.New("no open project holds the folder")

// RunRefused is what a NoRun launcher returns instead of running or
// typing a command; the reply gives reason and the command to run by hand.
type RunRefused struct{ reason string }

func (e *RunRefused) Error() string { return e.reason }

// noRunLauncher opens links and folders and focuses tabs as its
// launcher does, and refuses to run or type a command in a terminal.
type noRunLauncher struct {
	Launcher
	reason string
}

// NoRun wraps launcher for a caller that may not start a command: an
// open still focuses a live chat, and a resume replies with reason and
// the command to run by hand.
func NoRun(launcher Launcher, reason string) Launcher {
	return &noRunLauncher{Launcher: launcher, reason: reason}
}

func IsNoRun(launcher Launcher) bool {
	_, noRun := launcher.(*noRunLauncher)
	return noRun
}

func (l *noRunLauncher) RunInNewTerminal(context.Context, string) error {
	return &RunRefused{l.reason}
}

func (l *noRunLauncher) RunInNewTab(context.Context, string, string) error {
	return &RunRefused{l.reason}
}

func (l *noRunLauncher) TypeInTab(context.Context, string, string, string, bool) (bool, error) {
	return false, &RunRefused{l.reason}
}

// ErrAutomationDenied means macOS refused to let the server control a
// terminal app; the person allows it once per app in System Settings.
var ErrAutomationDenied = errors.New("macOS blocked controlling the app")

// ErrSystemEventsDenied means macOS refused to let the server control
// System Events, which pastes into Terminal and has its own Automation switch.
var ErrSystemEventsDenied = errors.New("macOS blocked controlling System Events")

// linkSchemes are the only schemes the server opens.
var linkSchemes = map[string]bool{"cursor": true, "vscode": true, "vscode-insiders": true, "vscodium": true, "claude": true, "codex": true, "t3code": true}

const LaunchTimeout = 15 * time.Second

func SupportsTabs(app string) bool { return lookupApp(app).supportsTabs() }

type Process struct {
	PID     int
	PPID    int
	TTY     string
	Command string
}

type Host struct {
	WezTermPath  func() (string, error)
	Processes    func() ([]Process, error)
	Environments func([]int) (map[int][]string, error)
	// EditorFolder finds the folder of the window of app, an editor's
	// name or a JetBrains IDE's bundle path, that holds folder.
	EditorFolder func(app, folder, home string) (string, bool)
	WebLink      func(string) bool
}

func System(goos string, host Host) Launcher {
	switch goos {
	case "darwin":
		return &macLauncher{host: host}
	case "linux":
		return &linuxLauncher{host: host, getenv: os.Getenv, start: startApart}
	case "windows":
		return &windowsLauncher{webLink: host.WebLink, run: run, start: startInNewConsole}
	default:
		return &unsupportedLauncher{}
	}
}

func CheckLink(link string, webLink func(string) bool) error {
	if webLink != nil && webLink(link) {
		return nil
	}
	parsed, err := url.Parse(link)
	if err != nil || !linkSchemes[parsed.Scheme] {
		return fmt.Errorf("refusing to open %q", link)
	}
	return nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	return runInput(ctx, "", name, args...)
}

// runInput runs a command like run, with input on its standard input.
func runInput(ctx context.Context, input, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, LaunchTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// osascript reports a refused Automation permission as error -1743.
		if strings.Contains(stderr.String(), "-1743") {
			return "", ErrAutomationDenied
		}
		// System Events reports keys it may not press as error 1002.
		if strings.Contains(stderr.String(), "(1002)") {
			return "", ErrAccessibilityDenied
		}
		// An unanswered Automation prompt holds osascript until the timeout.
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s: %w", name, ctx.Err())
		}
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

type unsupportedLauncher struct{}

func (*unsupportedLauncher) OpenLink(context.Context, string) error { return ErrNotHere }

func (*unsupportedLauncher) OpenFolder(context.Context, string, string) error { return ErrNotHere }

func (*unsupportedLauncher) ActivateApp(context.Context, string) error { return ErrNotHere }

func (*unsupportedLauncher) RunInNewTerminal(context.Context, string) error { return ErrNotHere }

func (*unsupportedLauncher) FocusTab(context.Context, string, string) (bool, error) {
	return false, ErrNotHere
}

func (*unsupportedLauncher) RunInNewTab(context.Context, string, string) error { return ErrNotHere }

func (*unsupportedLauncher) ShowTmuxPane(context.Context, int, string) (int, error) {
	return 0, ErrNotHere
}

func (*unsupportedLauncher) TitleTab(context.Context, string, string, string) (bool, error) {
	return false, ErrNotHere
}

func (*unsupportedLauncher) ReadTabNames(context.Context, string) ([]TerminalTab, error) {
	return nil, ErrNotHere
}

func (*unsupportedLauncher) TypeInTab(context.Context, string, string, string, bool) (bool, error) {
	return false, ErrNotHere
}

// ErrAccessibilityDenied means macOS refused to let the server press
// keys, which pasting into Terminal needs.
var ErrAccessibilityDenied = errors.New("macOS blocked pressing keys")

// ErrPasteDropped means macOS dropped the keys because the person has not
// allowed them in this app, which macOS 27.3 and newer ask for each app.
var ErrPasteDropped = errors.New("macOS dropped the keys")

// ErrNotInFront means the tab was found but its window did not come to
// the front, so a paste would land somewhere else.
var ErrNotInFront = errors.New("the tab did not come to the front")

func ShortTTY(tty string) string { return strings.TrimPrefix(tty, "/dev/") }

// ErrClipboardChanged means the clipboard Terminal would paste no longer
// holds the text the send checked.
var ErrClipboardChanged = errors.New("the clipboard changed")

const MaxSendBytes = 256 << 10
