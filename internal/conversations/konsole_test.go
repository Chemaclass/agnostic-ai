package conversations

import (
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/conversations/terminal"
)

func TestKeptEntries_KeepsOnlyTheNamedVariables(t *testing.T) {
	got := keptEntries([]string{"HOME=/home/dev", "KONSOLE_DBUS_SERVICE=:1.0", "KONSOLE_DBUS_SESSION=/Sessions/2", "KONSOLE_DBUS_ACTIVATION_COOKIE=secret", "CLAUDE_CODE_SESSION_ID=x", "ANTHROPIC_API_KEY=k"})
	want := []string{"KONSOLE_DBUS_SERVICE=:1.0", "KONSOLE_DBUS_SESSION=/Sessions/2", "CLAUDE_CODE_SESSION_ID=x"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHostOf_NamesKonsole(t *testing.T) {
	table := []ProcessInfo{{PID: 28, PPID: 7, Command: "konsole"}, {PID: 32, PPID: 28, TTY: "/dev/pts/0", Command: "bash"}}
	if host, ok := hostOf(table, 32); !ok || host.App != "Konsole" || !terminal.SupportsTabs("Konsole") {
		t.Errorf("host %+v ok %v, tab app %v", host, ok, terminal.SupportsTabs("Konsole"))
	}
}

func TestNotOpened_KonsoleRefusingTheCommandSaysTheTabOpened(t *testing.T) {
	err := notOpened(tabOpening{app: "Konsole", err: terminal.ErrKonsoleCommandsOff}, "cd '/tmp/app' && x")
	if !strings.Contains(err.Error(), "opened a Konsole tab") || !strings.Contains(err.Error(), "run this line there: cd '/tmp/app' && x") {
		t.Errorf("err %v", err)
	}
}

func TestNotOpenedInTab_KonsoleRefusalKeepsTheResumeCommand(t *testing.T) {
	reply := notOpenedInTab(tabOpening{app: "Konsole", err: terminal.ErrKonsoleCommandsOff}, `cd '/tmp/app' && claude --resume x`)
	if !strings.Contains(reply.Message, "Enable the security sensitive parts of the DBus API") || reply.Command == "" {
		t.Errorf("reply %+v", reply)
	}
}
