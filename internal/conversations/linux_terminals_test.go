package conversations

import (
	"context"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

// linuxTable is the process table ps -o comm= printed in Ubuntu 24.04
// with each terminal running sleep. Linux cuts a program's name to 15
// characters, and tmux renames its server.
func linuxTable() []ProcessInfo {
	return []ProcessInfo{
		{PID: 7, PPID: 1, Command: "openbox"},
		{PID: 22, PPID: 7, Command: "kitty"},
		{PID: 23, PPID: 7, Command: "wezterm-gui"},
		{PID: 25, PPID: 7, Command: "alacritty"},
		{PID: 26, PPID: 7, Command: "xfce4-terminal"},
		{PID: 31, PPID: 1, Command: "tmux: server"},
		{PID: 34, PPID: 31, TTY: "/dev/pts/0", Command: "sleep"},
		{PID: 46, PPID: 23, TTY: "/dev/pts/2", Command: "sleep"},
		{PID: 101, PPID: 1, Command: "gnome-terminal-"},
		{PID: 119, PPID: 26, TTY: "/dev/pts/4", Command: "sleep"},
		{PID: 158, PPID: 25, TTY: "/dev/pts/5", Command: "sleep"},
		{PID: 160, PPID: 101, TTY: "/dev/pts/6", Command: "sleep"},
		{PID: 194, PPID: 22, TTY: "/dev/pts/7", Command: "sleep"},
		{PID: 300, PPID: 1, Command: "cool-retro-term"},
		{PID: 301, PPID: 300, TTY: "/dev/pts/9", Command: "sleep"},
	}
}

func TestHostOf_NamesLinuxTerminalsByTheirProgram(t *testing.T) {
	cases := map[int]terminalHost{
		194: {App: "kitty", TTY: "/dev/pts/7"},
		46:  {App: "WezTerm", TTY: "/dev/pts/2"},
		160: {App: "GNOME Terminal", TTY: "/dev/pts/6"},
		158: {App: "Alacritty", TTY: "/dev/pts/5"},
		119: {App: "Xfce Terminal", TTY: "/dev/pts/4"},
		34:  {App: "tmux", TTY: "/dev/pts/0", tmuxServer: 31},
	}
	for pid, want := range cases {
		if host, ok := hostOf(linuxTable(), pid); !ok || host != want {
			t.Errorf("pid %d: got %+v %v, want %+v", pid, host, ok, want)
		}
	}
	if host, ok := hostOf(linuxTable(), 301); ok {
		t.Errorf("an unknown terminal was named %+v", host)
	}
}

func TestSwitchToHost_ATabSelectedBehindIsNotOpened(t *testing.T) {
	launcher := &fakeLauncher{focusOK: true, err: errNotInFront}
	placed := placement{process: liveProcess{PID: 46}, host: terminalHost{App: "WezTerm", TTY: "pts/2"}}

	reply := switchToHost(context.Background(), "", placed, fakeProcesses{}, launcher, "")

	if want := (OpenReply{Message: "Selected the WezTerm tab that runs it. Bring its window forward if needed."}); reply != want {
		t.Errorf("reply %+v, want %+v", reply, want)
	}
}

func TestSwitchToHost_NamesATerminalWithNoTabSupport(t *testing.T) {
	placed := placement{process: liveProcess{PID: 158}, host: terminalHost{App: "GNOME Terminal", TTY: "pts/5"}}

	reply := switchToHost(context.Background(), "", placed, fakeProcesses{}, terminal.System("linux", LauncherHost()), "")

	if want := "It runs in GNOME Terminal on pts/5 (process 158). Switch to it there."; reply.Message != want || reply.Opened {
		t.Errorf("reply %+v, want %q", reply, want)
	}
}

func TestSwitchToHost_KeepsTheKittySetupStepsOnLinux(t *testing.T) {
	launcher := &fakeLauncher{focusErr: terminal.ErrKittyRemoteControlOff, err: errNotHere}
	placed := placement{process: liveProcess{PID: 195}, host: terminalHost{App: "kitty", TTY: "/dev/pts/7"}}

	reply := switchToHost(context.Background(), "", placed, fakeProcesses{}, launcher, "")

	if !strings.Contains(reply.Message, "allow_remote_control socket-only") || !strings.Contains(reply.Message, "pts/7") {
		t.Errorf("reply %q", reply.Message)
	}
}

func TestProgramOf_KeepsATmuxPathWithASpace(t *testing.T) {
	if got := terminal.Program("/Users/a b/bin/tmux"); got != "tmux" {
		t.Errorf("got %q", got)
	}
}

func TestPasteKey_IsTheTerminalShortcutOfEachSystem(t *testing.T) {
	for goos, want := range map[string]string{"darwin": "Cmd+V", "linux": "Ctrl+Shift+V", "windows": "Ctrl+V"} {
		if got := pasteKeyOn(goos); got != want {
			t.Errorf("%s: got %q, want %q", goos, got, want)
		}
	}
}
