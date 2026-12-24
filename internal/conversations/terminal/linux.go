package terminal

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/shellquote"
)

// linuxTerminal is the terminal Debian and Ubuntu let the person choose.
const linuxTerminal = "x-terminal-emulator"

// linkWait is how long xdg-open gets to pass a link on.
const linkWait = 5 * time.Second

type linuxLauncher struct {
	host   Host
	getenv func(string) string
	// start starts a program and returns without waiting for it.
	start func(name string, args ...string) error
}

// startApart starts a program in its own session: a terminal window
// stays open after the request that opened it ends, and after the
// server's own terminal closes.
func startApart(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (l *linuxLauncher) OpenLink(ctx context.Context, link string) error {
	if err := CheckLink(link, l.host.WebLink); err != nil {
		return err
	}
	return handOver(ctx, linkWait, "xdg-open", link)
}

// handOver runs a program that passes its arguments on to another app,
// and reports the failure it ends with. That app inherits the output, so
// collecting it would last until the person closes the app. A program
// that still runs after wait has become the app, as xdg-open does
// outside a desktop environment.
func handOver(ctx context.Context, wait time.Duration, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (*linuxLauncher) OpenFolder(context.Context, string, string) error { return ErrNotHere }

func (*linuxLauncher) ActivateApp(context.Context, string) error { return ErrNotHere }

// RunInNewTerminal runs command in the person's interactive shell, so
// a tool found only through their shell startup files is found, then
// keeps a shell open, as a macOS Terminal window does. A server with no
// display, such as one reached over SSH, would show no window.
func (l *linuxLauncher) RunInNewTerminal(_ context.Context, command string) error {
	if l.getenv("DISPLAY") == "" && l.getenv("WAYLAND_DISPLAY") == "" {
		return ErrNotHere
	}
	shell := l.getenv("SHELL")
	if shell == "" {
		shell = "sh"
	}
	err := l.start(linuxTerminal, "-e", shell, "-ic", command+"; exec "+shellquote.POSIX(shell))
	if errors.Is(err, exec.ErrNotFound) {
		return ErrNotHere
	}
	return err
}

func (l *linuxLauncher) FocusTab(ctx context.Context, app, tty string) (bool, error) {
	if driver := l.host.bindCommand(linuxCommandTabs[app]); driver != nil {
		return driver.focus(ctx, tty)
	}
	return false, ErrNotHere
}

func (l *linuxLauncher) RunInNewTab(ctx context.Context, app, command string) error {
	if driver := l.host.bindCommand(linuxCommandTabs[app]); driver != nil {
		return driver.newTab(ctx, command)
	}
	return ErrNotHere
}

func (*linuxLauncher) ShowTmuxPane(ctx context.Context, server int, tty string) (int, error) {
	return tmuxServers{run: run, path: tmuxPath, sockets: tmuxSockets}.show(ctx, server, tty)
}

func (l *linuxLauncher) TitleTab(ctx context.Context, app, tty, title string) (bool, error) {
	if driver := l.host.bindCommand(linuxCommandTabs[app]); driver != nil {
		return driver.title(ctx, tty, title)
	}
	return false, ErrNotHere
}

func (l *linuxLauncher) ReadTabNames(ctx context.Context, app string) ([]TerminalTab, error) {
	if driver, ok := l.host.tabNameReader(linuxCommandTabs[app]); ok {
		return driver.readTabNames(ctx)
	}
	return nil, ErrNotHere
}

func (l *linuxLauncher) TypeInTab(ctx context.Context, app, tty, text string, _ bool) (bool, error) {
	if driver := l.host.bindCommand(linuxCommandTabs[app]); driver != nil {
		return driver.typeIn(ctx, tty, text)
	}
	return false, ErrNotHere
}
