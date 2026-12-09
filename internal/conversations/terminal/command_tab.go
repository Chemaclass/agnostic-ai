package terminal

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// ErrNoTabCommand means the command that drives a tab app is missing
// or could not reach the app, as when the app is not running.
var ErrNoTabCommand = errors.New("its command could not reach the app")

// TabSetupError says what the person must change before a tab app
// can be driven. It counts as ErrNoTabCommand.
type TabSetupError string

func (e TabSetupError) Error() string { return string(e) }

func (e TabSetupError) Is(target error) bool { return target == ErrNoTabCommand }

// commandTab drives a tab app through its own command instead of
// AppleScript. Each value goes in as an argument of its own.
type commandTab interface {
	focus(ctx context.Context, tty string) (bool, error)
	title(ctx context.Context, tty, title string) (bool, error)
	typeIn(ctx context.Context, tty, text string) (bool, error)
	newTab(ctx context.Context, command string) error
}

type tabNameReader interface {
	readTabNames(context.Context) ([]TerminalTab, error)
}

func commandTabNameReader(app, goos string) (tabNameReader, bool) {
	var driver commandTab
	switch goos {
	case "darwin":
		driver = commandTabs[app]
	case "linux":
		driver = linuxCommandTabs[app]
	}
	reader, ok := driver.(tabNameReader)
	return reader, ok
}

func (h Host) bindCommand(driver commandTab) commandTab {
	switch driver := driver.(type) {
	case weztermTab:
		if h.WezTermPath != nil {
			driver.path = h.WezTermPath
		}
		return driver
	case kittyTab:
		if driver.table == nil {
			driver.table = h.Processes
		}
		if driver.table == nil {
			return nil
		}
		return driver
	case konsoleTab:
		if driver.table == nil {
			driver.table = h.Processes
		}
		if driver.environ == nil {
			driver.environ = h.Environments
		}
		if driver.table == nil || driver.environ == nil {
			return nil
		}
		return driver
	default:
		return driver
	}
}

func (h Host) tabNameReader(driver commandTab) (tabNameReader, bool) {
	reader, ok := h.bindCommand(driver).(tabNameReader)
	return reader, ok
}

var commandTabs = map[string]commandTab{
	"WezTerm": weztermTab{run: run, runInput: runInput, path: func() (string, error) { return bundledCommand("WezTerm.app", "wezterm") }},
	"kitty":   kittyTab{run: run, path: func() (string, error) { return bundledCommand("kitty.app", "kitty") }, socket: ownSocket, unwrapLogin: true},
}

// linuxCommandTabs drive the same apps on Linux, from PATH, without
// bringing their windows forward.
var linuxCommandTabs = map[string]commandTab{
	"WezTerm": weztermTab{run: run, runInput: runInput, path: func() (string, error) { return commandOnPath("wezterm") }, noRaising: true},
	"kitty":   kittyTab{run: run, path: func() (string, error) { return commandOnPath("kitty") }, socket: ownSocket, noRaising: true},
	"Konsole": konsoleTab{run: run},
}

func commandOnPath(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	return "", ErrNoTabCommand
}

// bundledCommand finds an app's command. The companion started from
// Finder has no shell PATH, so the app bundles come first.
func bundledCommand(bundle, name string) (string, error) {
	candidates := []string{filepath.Join("/Applications", bundle, "Contents", "MacOS", name)}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, "Applications", bundle, "Contents", "MacOS", name))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	return "", ErrNoTabCommand
}
