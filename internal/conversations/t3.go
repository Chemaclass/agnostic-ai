package conversations

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// t3Thread marks a row T3 Code runs. process is the Claude Code process
// of a running session: T3 Code names its thread only in the environment
// of that process.
type t3Thread struct {
	process liveProcess
}

const t3ThreadVar = "T3CODE_THREAD_ID"

// t3Route opens a T3 Code row in T3 Code. Its link is found at open
// time, since the scan reads no process environment.
var t3Route = Route{Kind: RouteLink, Label: "Open in T3 Code"}

const t3Unlinked = "This conversation belongs to T3 Code, and agnostic-ai cannot tell which T3 Code thread it is. Open it in T3 Code."

var t3Environments = readEnvironments

// openT3 opens the T3 Code thread of c. A row that names no thread gets
// no link, since T3 Code ignores one it cannot place, and no resume,
// which would compete with the copy T3 Code runs.
func openT3(ctx context.Context, c Conversation, processes Processes, launcher Launcher) OpenReply {
	link, ok := t3Link(*c.t3, processes)
	if !ok {
		return OpenReply{Message: t3Unlinked}
	}
	c.Open.Link = link
	return openLink(ctx, c, launcher)
}

func t3Link(thread t3Thread, processes Processes) (string, bool) {
	pid := thread.process.PID
	if pid <= 0 || !processes.Alive(pid, thread.process.ProcStart) {
		return "", false
	}
	environments, err := t3Environments([]int{pid})
	if err != nil {
		return "", false
	}
	threadID, ok := environmentValue(environments[pid], t3ThreadVar)
	if !ok {
		return "", false
	}
	environmentID, ok := t3EnvironmentID()
	if !ok {
		return "", false
	}
	return "t3code://threads/" + url.PathEscape(environmentID) + "/" + url.PathEscape(threadID), true
}

// t3EnvironmentID is the id T3 Code gives this machine, the first part
// of a thread link.
func t3EnvironmentID() (string, bool) {
	home := os.Getenv("T3CODE_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		home = filepath.Join(userHome, ".t3")
	}
	raw, err := os.ReadFile(filepath.Join(home, "userdata", "environment-id"))
	id := strings.TrimSpace(string(raw))
	return id, err == nil && id != ""
}

// environmentValue is the value of name in NAME=value entries. A name
// set twice is ambiguous and gives none.
func environmentValue(entries []string, name string) (string, bool) {
	var value string
	found := 0
	for _, entry := range entries {
		if key, v, ok := strings.Cut(entry, "="); ok && key == name {
			value = v
			found++
		}
	}
	return value, found == 1 && value != ""
}
