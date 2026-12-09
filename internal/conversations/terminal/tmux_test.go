package terminal

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func testTmux(commands *fakeCommands) tmuxServers {
	return tmuxServers{run: commands.run, path: func() (string, error) { return "tmux", nil }, sockets: func() []string { return []string{"/tmp/tmux-501/default", "/tmp/tmux-501/work"} }}
}

func TestTmux_SelectsThePaneInTheSessionOfTheLatestClient(t *testing.T) {
	panes := "/tmp/tmux-501/work list-panes -a -F #{pid}\t#{pane_tty}\t#{pane_id}\t#{session_id}\t#{window_id}"
	clients := "/tmp/tmux-501/work list-clients -F #{client_pid}\t#{session_id}\t#{client_activity}"
	commands := &fakeCommands{
		out: map[string]string{
			"tmux -S " + panes:   "600\t/dev/ttys011\t%0\t$0\t@0\n600\t/dev/ttys012\t%3\t$1\t@2\n600\t/dev/ttys012\t%3\t$4\t@2\n",
			"tmux -S " + clients: "703\t$1\t1795288600\n802\t$4\t1795288623\n900\t$0\t1795288699\n",
		},
		errs: map[string]error{"tmux -S /tmp/tmux-501/default": errors.New("no server running")},
	}

	client, err := testTmux(commands).show(context.Background(), 600, "/dev/ttys012")

	want := []string{
		"tmux -S /tmp/tmux-501/default list-panes -a -F #{pid}\t#{pane_tty}\t#{pane_id}\t#{session_id}\t#{window_id}",
		"tmux -S " + panes,
		"tmux -S " + clients,
		"tmux -S /tmp/tmux-501/work select-window -t $4:@2",
		"tmux -S /tmp/tmux-501/work select-pane -t %3",
	}
	if client != 802 || err != nil || strings.Join(commands.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("client %d err %v calls:\n%s", client, err, strings.Join(commands.calls, "\n"))
	}
}

func TestTmux_ADetachedSessionSelectsNothing(t *testing.T) {
	commands := &fakeCommands{out: map[string]string{
		"tmux -S /tmp/tmux-501/default list-panes":   "600\t/dev/ttys012\t%3\t$1\t@2\n",
		"tmux -S /tmp/tmux-501/default list-clients": "900\t$0\t1795288699\n",
	}}

	client, err := testTmux(commands).show(context.Background(), 600, "/dev/ttys012")

	if client != 0 || err != nil || len(commands.calls) != 2 {
		t.Errorf("client %d err %v calls %q", client, err, commands.calls)
	}
}

func TestTmux_AnotherServersPaneOnTheSameTTYIsNotIt(t *testing.T) {
	commands := &fakeCommands{out: map[string]string{
		"tmux -S /tmp/tmux-501/default list-panes": "555\t/dev/ttys012\t%3\t$1\t@2\n",
	}}

	client, err := testTmux(commands).show(context.Background(), 600, "/dev/ttys012")

	if client != 0 || err != nil {
		t.Errorf("client %d err %v calls %q", client, err, commands.calls)
	}
}
