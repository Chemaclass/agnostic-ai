package conversations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

func TestSyncTabNames_WezTermFollowsItsTabWithF2Protection(t *testing.T) {
	firstTTY, secondTTY := "/dev/ttys004", "/dev/ttys005"
	if runtime.GOOS == "linux" {
		firstTTY, secondTTY = "/dev/pts/4", "/dev/pts/5"
	}
	const list = "wezterm cli --no-auto-start list"
	twoTabs := fmt.Sprintf(`[
	  {"tab_id":0,"pane_id":0,"title":"shell","tab_title":"Seen before F2","tty_name":%q},
	  {"tab_id":1,"pane_id":1,"title":"other shell","tab_title":"","tty_name":%q}
	]`, firstTTY, secondTTY)
	dir := t.TempDir()
	listing := filepath.Join(dir, "listing.json")
	calls := filepath.Join(dir, "calls")
	program := filepath.Join(dir, "wezterm")
	t.Setenv("AGNOSTIC_WEZTERM_LISTING", listing)
	t.Setenv("AGNOSTIC_WEZTERM_CALLS", calls)
	if err := os.WriteFile(program, []byte(`#!/bin/sh
printf 'wezterm %s\n' "$*" >> "$AGNOSTIC_WEZTERM_CALLS"
cat "$AGNOSTIC_WEZTERM_LISTING"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listing, []byte(twoTabs), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTabSync(t)
	table := ghosttyTable(
		ghosttyTab(firstTTY, 45469, 45864, "claude"),
		ghosttyTab(secondTTY, 45569, 45964, "claude"),
	)
	table[0].Command = "wezterm-gui"
	s.scanner.Processes = processesWithTable(table)
	ctx := context.Background()
	host := LauncherHost()
	host.WezTermPath = func() (string, error) { return program, nil }
	launcher := terminal.System(runtime.GOOS, host)
	s.scanner.Scan(ctx, ScanOptions{})
	failures := s.scanner.SyncTabNames(ctx, launcher, s.inTool)
	raw, err := os.ReadFile(calls)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var commands []string
	if len(raw) != 0 {
		commands = strings.Split(strings.TrimSpace(string(raw)), "\n")
	}

	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		if len(failures) != 0 || len(commands) != 0 || len(s.named) != 0 {
			t.Errorf("on %s, failures = %v, calls = %q, renamed = %q", runtime.GOOS, failures, commands, s.named)
		}
		return
	}
	if want := []string{list + " --format json"}; !reflect.DeepEqual(commands, want) {
		t.Errorf("calls = %q, want %q", commands, want)
	}
	if want := []string{idSafari + " Seen before F2"}; len(failures) != 0 || !reflect.DeepEqual(s.named, want) {
		t.Fatalf("failures = %v, renamed = %q, want %q", failures, s.named, want)
	}
	if title := s.title(t, idCache); title != "Fix the build" {
		t.Errorf("the other chat's title = %q", title)
	}

	writer := pendingTabWrite{fakeLauncher: s.launcher, started: make(chan struct{}), finish: make(chan error)}
	defer close(writer.finish)
	if _, err := s.scanner.RenameChat(ctx, ChatRename{
		Tool: ToolClaude, ID: idSafari, Title: "from F2", InTool: s.inTool, TabLauncher: writer,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-writer.started:
	case <-time.After(time.Second):
		t.Fatal("the F2 tab write did not start")
	}
	if err := os.WriteFile(listing, []byte(strings.Replace(twoTabs, "Seen before F2", "Unread older title", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if failures := s.scanner.SyncTabNames(ctx, launcher, s.inTool); len(failures) != 0 {
		t.Errorf("reverse sync during F2: %v", failures)
	}
	if want := []string{idSafari + " Seen before F2", idSafari + " from F2"}; !reflect.DeepEqual(s.named, want) {
		t.Errorf("renamed = %q, want %q", s.named, want)
	}
	if title := s.title(t, idSafari); title != "from F2" {
		t.Errorf("chat title while the F2 tab write is pending = %q", title)
	}
}
