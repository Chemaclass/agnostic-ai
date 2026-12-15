package conversations

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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
	link, ok := t3Link(ctx, c, processes)
	if !ok {
		return OpenReply{Message: t3Unlinked}
	}
	c.Open.Link = link
	return openLink(ctx, c, launcher)
}

// t3Link reads the thread from the running process first, then from
// T3 Code's own database, which also knows ended sessions and Codex
// threads.
func t3Link(ctx context.Context, c Conversation, processes Processes) (string, bool) {
	home, ok := t3Home()
	if !ok {
		return "", false
	}
	environmentID, ok := t3EnvironmentID(home)
	if !ok {
		return "", false
	}
	threadID, ok := t3RunningThread(*c.t3, processes)
	if !ok {
		threadID, ok = t3StoredThread(ctx, c, home)
	}
	if !ok {
		return "", false
	}
	return "t3code://threads/" + url.PathEscape(environmentID) + "/" + url.PathEscape(threadID), true
}

func t3RunningThread(thread t3Thread, processes Processes) (string, bool) {
	pid := thread.process.PID
	if pid <= 0 || !processes.Alive(pid, thread.process.ProcStart) {
		return "", false
	}
	environments, err := t3Environments([]int{pid})
	if err != nil {
		return "", false
	}
	return environmentValue(environments[pid], t3ThreadVar)
}

// t3Home is the folder T3 Code keeps its data in. T3CODE_HOME is read
// from this server's environment, not T3 Code's, so it only helps when
// both were started with it.
func t3Home() (string, bool) {
	if home := os.Getenv("T3CODE_HOME"); home != "" {
		// A relative path would not survive the file: URI sqlite3 opens.
		abs, err := filepath.Abs(home)
		return abs, err == nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(userHome, ".t3"), true
}

var t3SQLite SQLiteQuery = RunSQLite

// t3LookupTimeout bounds the database read, so a slow or locked
// database delays the reply only briefly.
const t3LookupTimeout = 2 * time.Second

// t3Drivers names each tool the way T3 Code's driver column does. The
// provider column holds an instance id a person can name, such as
// claude-work.
var t3Drivers = map[Tool]string{ToolClaude: "claudeAgent", ToolCodex: "codex"}

// t3NativeID admits the session and thread ids that go into the query
// as literals.
var t3NativeID = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// t3StoredThread finds the thread in T3 Code's database that runs the
// Claude session or Codex thread c, skipping a thread deleted in T3
// Code. The database is T3 Code's private state: any error, including
// a schema it no longer matches, gives no thread.
func t3StoredThread(ctx context.Context, c Conversation, home string) (string, bool) {
	driver, ok := t3Drivers[c.Tool]
	if !ok || !t3NativeID.MatchString(c.ID) {
		return "", false
	}
	db := filepath.Join(home, "userdata", "statev2.sqlite")
	if _, err := os.Stat(db); err != nil {
		return "", false
	}
	query := "SELECT pt.thread_id FROM orchestration_v2_projection_provider_threads AS pt" +
		" JOIN orchestration_v2_projection_threads AS t ON t.thread_id = pt.thread_id" +
		" WHERE t.deleted_at IS NULL" +
		" AND COALESCE(pt.driver, json_extract(pt.payload_json, '$.nativeThreadRef.driver')) = '" + driver + "'" +
		" AND json_extract(pt.payload_json, '$.nativeThreadRef.nativeId') = '" + c.ID + "'" +
		" ORDER BY pt.updated_at DESC LIMIT 1"
	type row struct {
		ThreadID string `json:"thread_id"`
	}
	ctx, cancel := context.WithTimeout(ctx, t3LookupTimeout)
	defer cancel()
	rows, err := queryRows[row](ctx, t3SQLite, db, query)
	if err != nil || len(rows) == 0 || rows[0].ThreadID == "" {
		return "", false
	}
	return rows[0].ThreadID, true
}

// moveTerminalT3Sessions turns each running T3 Code Claude row whose
// process runs in a known terminal app, and is not the copy T3 Code
// drives itself, into a terminal row. It reads the scan's one process
// table and the command lines of those rows only, in one call.
func moveTerminalT3Sessions(rows []Conversation, readTable func() ([]ProcessInfo, error), args func(pids []int) map[int]string) {
	var candidates []*Conversation
	var table []ProcessInfo
	for i := range rows {
		c := &rows[i]
		if c.Tool != ToolClaude || c.t3 == nil || !c.Live || c.t3.process.PID <= 0 {
			continue
		}
		if table == nil {
			var err error
			if table, err = readTable(); err != nil || len(table) == 0 {
				return
			}
		}
		if _, ok := hostOf(table, c.t3.process.PID); ok {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		return
	}
	pids := make([]int, len(candidates))
	for i, c := range candidates {
		pids[i] = c.t3.process.PID
	}
	commands := args(pids)
	for _, c := range candidates {
		if command := commands[c.t3.process.PID]; command != "" && !t3Driven(command) {
			claudeTerminalRoute(c, c.t3.process)
		}
	}
}

// t3Driven reports whether command is a claude T3 Code drives: it takes
// its input as stream-json, which a person in a terminal never types. A
// T3 server started from a terminal tab passes that tab's tty to it.
func t3Driven(command string) bool {
	fields := strings.Fields(command)
	for i, field := range fields {
		if field == "--input-format=stream-json" || (field == "--input-format" && i+1 < len(fields) && fields[i+1] == "stream-json") {
			return true
		}
	}
	return false
}

// t3EnvironmentID is the id T3 Code gives this machine, the first part
// of a thread link.
func t3EnvironmentID(dir string) (string, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "userdata", "environment-id"))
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
