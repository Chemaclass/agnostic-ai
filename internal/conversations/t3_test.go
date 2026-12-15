package conversations

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const t3EnvironmentFixture = "11111111-2222-4333-8444-555555555555"

func withT3(t *testing.T, environmentID string, environments map[int][]string, err error) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("T3CODE_HOME", home)
	if environmentID != "" {
		write(t, filepath.Join(home, "userdata", "environment-id"), environmentID+"\n")
	}
	saved := t3Environments
	t3Environments = func([]int) (map[int][]string, error) { return environments, err }
	t.Cleanup(func() { t3Environments = saved })
	return home
}

const t3ProviderThreads = "CREATE TABLE orchestration_v2_projection_provider_threads (provider_thread_id TEXT PRIMARY KEY, thread_id TEXT, owner_node_id TEXT, provider TEXT NOT NULL, provider_session_id TEXT, status TEXT, first_run_ordinal INTEGER, last_run_ordinal INTEGER, updated_at TEXT, payload_json TEXT, driver TEXT, provider_instance_id TEXT);" +
	"CREATE TABLE orchestration_v2_projection_threads (thread_id TEXT PRIMARY KEY, title TEXT, archived_at TEXT, deleted_at TEXT);"

// t3Database writes T3 Code's database under home with the sqlite3
// command, running script after schema.
func t3Database(t *testing.T, home, schema, script string) {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not installed")
	}
	db := filepath.Join(home, "userdata", "statev2.sqlite")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("sqlite3", db, schema+script).CombinedOutput(); err != nil {
		t.Fatalf("create: %v %s", err, out)
	}
}

// t3ProviderThread is a row of T3 Code's provider thread table that
// ties nativeID to threadID, with the thread it names. provider is the
// instance id a person may rename; driver is the kind of tool, and an
// empty driver leaves the column NULL.
func t3ProviderThread(provider, driver, nativeID, threadID, updatedAt string) string {
	payload := `{"appThreadId":"` + threadID + `","nativeThreadRef":{"driver":"` + cmp.Or(driver, provider) + `","nativeId":"` + nativeID + `","strength":"strong"}}`
	driverColumn := "NULL"
	if driver != "" {
		driverColumn = "'" + driver + "'"
	}
	return "INSERT INTO orchestration_v2_projection_provider_threads (provider_thread_id, thread_id, provider, driver, updated_at, payload_json) VALUES ('" +
		provider + ":" + threadID + "', '" + threadID + "', '" + provider + "', " + driverColumn + ", '" + updatedAt + "', '" + payload + "');" +
		"INSERT OR IGNORE INTO orchestration_v2_projection_threads (thread_id, title) VALUES ('" + threadID + "', 'Fix the build');"
}

func TestOpen_LinksTheT3CodeThreadItsDatabaseNames(t *testing.T) {
	rows := t3ProviderThread("claude-work", "claudeAgent", idSafari, "thread-old", "2026-12-15T08:00:00.000Z") +
		t3ProviderThread("claude-work", "claudeAgent", idSafari, "thread:a%b", "2026-12-15T09:00:00.000Z") +
		t3ProviderThread("codex", "", idCache, "codex-thread", "2026-12-15T09:00:00.000Z")
	for name, tc := range map[string]struct {
		row  Conversation
		want string
	}{
		"ended Claude session": {t3Row(ToolClaude, 0), "thread:a%25b"},
		"Codex thread":         {Conversation{Tool: ToolCodex, App: AppDesktop, ID: idCache, Folder: "/tmp/app", Open: t3Route, t3: &t3Thread{}}, "codex-thread"},
	} {
		t.Run(name, func(t *testing.T) {
			home := withT3(t, "env/1", nil, nil)
			t3Database(t, home, t3ProviderThreads, rows)
			launcher := &fakeLauncher{}

			reply := Open(context.Background(), tc.row, fakeProcesses{}, launcher)

			want := "link t3code://threads/env%2F1/" + tc.want
			if !reply.Opened || !slices.Equal(launcher.calls, []string{want}) {
				t.Errorf("reply %s calls %v, want the call %q", asJSON(t, reply), launcher.calls, want)
			}
		})
	}
}

func TestOpen_PrefersTheT3CodeThreadARunningSessionNames(t *testing.T) {
	home := withT3(t, t3EnvironmentFixture, map[int][]string{4242: {"T3CODE_THREAD_ID=thread-live"}}, nil)
	t3Database(t, home, t3ProviderThreads, t3ProviderThread("claudeAgent", "claudeAgent", idSafari, "thread-stored", "2026-12-15T09:00:00.000Z"))
	launcher := &fakeLauncher{}

	Open(context.Background(), t3Row(ToolClaude, 4242), fakeProcesses{alive: map[int]bool{4242: true}}, launcher)

	if want := "link t3code://threads/" + t3EnvironmentFixture + "/thread-live"; !slices.Equal(launcher.calls, []string{want}) {
		t.Errorf("calls %v, want %q", launcher.calls, want)
	}
}

func TestOpen_RepliesWithoutALinkWhenT3CodesDatabaseCannotTell(t *testing.T) {
	for name, tc := range map[string]struct {
		schema string
		rows   string
	}{
		"unknown schema":     {"CREATE TABLE orchestration_v2_projection_provider_threads (id TEXT, thread TEXT);", "INSERT INTO orchestration_v2_projection_provider_threads VALUES ('" + idSafari + "', 'thread-1');"},
		"no table":           {"CREATE TABLE other (id TEXT);", ""},
		"another tool's row": {t3ProviderThreads, t3ProviderThread("claudeAgent", "codex", idSafari, "thread-1", "2026-12-15T09:00:00.000Z")},
		"deleted thread":     {t3ProviderThreads, t3ProviderThread("claudeAgent", "claudeAgent", idSafari, "thread-1", "2026-12-15T09:00:00.000Z") + "UPDATE orchestration_v2_projection_threads SET deleted_at = '2026-12-15T10:00:00.000Z';"},
		"no threads table":   {strings.Replace(t3ProviderThreads, "CREATE TABLE orchestration_v2_projection_threads", "CREATE TABLE other_threads", 1), "INSERT INTO orchestration_v2_projection_provider_threads (provider_thread_id, thread_id, provider, driver, payload_json) VALUES ('p', 'thread-1', 'claudeAgent', 'claudeAgent', '{\"nativeThreadRef\":{\"nativeId\":\"" + idSafari + "\"}}');"},
		"bad payload":        {t3ProviderThreads, "INSERT INTO orchestration_v2_projection_provider_threads (provider_thread_id, thread_id, provider, payload_json) VALUES ('p', 'thread-1', 'claudeAgent', 'not json');INSERT INTO orchestration_v2_projection_threads (thread_id) VALUES ('thread-1');"},
	} {
		t.Run(name, func(t *testing.T) {
			home := withT3(t, t3EnvironmentFixture, nil, nil)
			t3Database(t, home, tc.schema, tc.rows)
			launcher := &fakeLauncher{}

			reply := Open(context.Background(), t3Row(ToolClaude, 0), fakeProcesses{}, launcher)

			if reply.Opened || reply.Message != t3Unlinked || len(launcher.calls) != 0 {
				t.Errorf("reply %s calls %v", asJSON(t, reply), launcher.calls)
			}
		})
	}
}

func t3Row(tool Tool, pid int) Conversation {
	c := Conversation{Tool: tool, App: AppDesktop, ID: idSafari, Folder: "/tmp/app", Open: t3Route, t3: &t3Thread{}}
	c.t3.process.PID = pid
	return c
}

func TestOpen_LinksTheT3CodeThreadARunningSessionNames(t *testing.T) {
	withT3(t, t3EnvironmentFixture, map[int][]string{4242: {"T3CODE_THREAD_ID=thread:a%b"}}, nil)
	launcher := &fakeLauncher{}

	reply := Open(context.Background(), t3Row(ToolClaude, 4242), fakeProcesses{alive: map[int]bool{4242: true}}, launcher)

	want := "link t3code://threads/" + t3EnvironmentFixture + "/thread:a%25b"
	if !reply.Opened || reply.Message != "Opened in T3 Code." || !slices.Equal(launcher.calls, []string{want}) {
		t.Errorf("reply %s calls %v, want the call %q", asJSON(t, reply), launcher.calls, want)
	}
}

func TestOpen_RepliesWithoutALinkWhenNoT3CodeThreadIsNamed(t *testing.T) {
	running := fakeProcesses{alive: map[int]bool{4242: true}}
	named := map[int][]string{4242: {"T3CODE_THREAD_ID=thread-1"}}
	for name, tc := range map[string]struct {
		row           Conversation
		processes     fakeProcesses
		environmentID string
		environments  map[int][]string
		err           error
	}{
		"ended session":                {t3Row(ToolClaude, 0), running, t3EnvironmentFixture, named, nil},
		"process that ended":           {t3Row(ToolClaude, 4242), fakeProcesses{}, t3EnvironmentFixture, named, nil},
		"Codex thread":                 {t3Row(ToolCodex, 0), running, t3EnvironmentFixture, named, nil},
		"no thread in its environment": {t3Row(ToolClaude, 4242), running, t3EnvironmentFixture, map[int][]string{4242: nil}, nil},
		"unreadable environment":       {t3Row(ToolClaude, 4242), running, t3EnvironmentFixture, nil, errors.New("denied")},
		"no environment id":            {t3Row(ToolClaude, 4242), running, "", named, nil},
	} {
		t.Run(name, func(t *testing.T) {
			withT3(t, tc.environmentID, tc.environments, tc.err)
			launcher := &fakeLauncher{}

			reply := Open(context.Background(), tc.row, tc.processes, launcher)

			if reply.Opened || reply.Message != t3Unlinked || reply.Command != "" || len(launcher.calls) != 0 {
				t.Errorf("reply %s calls %v", asJSON(t, reply), launcher.calls)
			}
		})
	}
}

func TestKeptEntries_KeepsTheT3CodeThread(t *testing.T) {
	if kept := keptEntries([]string{"T3CODE_THREAD_ID=thread-1", "API_KEY=secret"}); !slices.Equal(kept, []string{"T3CODE_THREAD_ID=thread-1"}) {
		t.Errorf("kept = %v", kept)
	}
}

func TestScan_ClosesAT3CodeSessionOnceItsProcessEnds(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{alive: map[int]bool{4242: true}})
	project := filepath.Join(stores.ClaudeDir, "projects", "-tmp-app")
	for _, id := range []string{idSafari, idCache} {
		write(t, filepath.Join(project, id+".jsonl"), lines(
			obj{"type": "user", "cwd": "/tmp/app", "entrypoint": "t3-code", "timestamp": "2026-11-07T08:00:00.000Z", "message": obj{"role": "user", "content": "Fix the build"}},
		))
	}
	write(t, filepath.Join(stores.ClaudeDir, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idSafari+`","kind":"interactive","entrypoint":"t3-code"}`)
	write(t, filepath.Join(stores.ClaudeDir, "sessions", "999.json"), `{"pid":999,"sessionId":"`+idCache+`","kind":"interactive","entrypoint":"t3-code"}`)
	scanner.Now = func() time.Time { return time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC) }

	view := scanner.Scan(context.Background(), ScanOptions{})

	running, ended := byID(t, view, idSafari), byID(t, view, idCache)
	if running.App != AppDesktop || running.State != StateActive || running.Open != t3Route || running.t3 == nil || running.t3.process.PID != 4242 {
		t.Errorf("running T3 Code session = %s", asJSON(t, running))
	}
	if ended.State != StateDormant || ended.t3 == nil || ended.t3.process.PID != 0 {
		t.Errorf("ended T3 Code session = %s", asJSON(t, ended))
	}
	if scanner.wouldResume(running) {
		t.Error("opening a T3 Code session resumes nothing, so it must not wait for a read")
	}
}

// t3SessionScanner lists one running Claude Code session with entrypoint
// t3-code, process 4242 running command, over table.
func t3SessionScanner(t *testing.T, table []ProcessInfo, command string) *Scanner {
	t.Helper()
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{alive: map[int]bool{4242: true}, table: table, args: map[int]string{4242: command}})
	write(t, filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", idSafari+".jsonl"), lines(
		obj{"type": "user", "cwd": "/tmp/app", "entrypoint": "t3-code", "timestamp": "2026-11-07T08:00:00.000Z", "message": obj{"role": "user", "content": "Fix the build"}},
	))
	write(t, filepath.Join(stores.ClaudeDir, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idSafari+`","kind":"interactive","entrypoint":"t3-code"}`)
	scanner.Now = func() time.Time { return time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC) }
	return scanner
}

const t3DrivenClaude = "claude --output-format stream-json --verbose --input-format stream-json --resume=" + idSafari + " --allowedTools=mcp__t3-code__*"

func TestScan_ListsAT3CodeSessionThatRunsInATerminalAsATerminalRow(t *testing.T) {
	scanner := t3SessionScanner(t, []ProcessInfo{
		{PID: 400, PPID: 1, Command: "/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal"},
		{PID: 401, PPID: 400, TTY: "/dev/ttys004", Command: "/usr/bin/login"},
		{PID: 4242, PPID: 401, TTY: "/dev/ttys004", Command: "claude"},
	}, "claude")

	c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari)

	want := Route{Kind: RouteFocus, Label: "Switch to Terminal", Command: "cd '/tmp/app' && claude --resume " + idSafari}
	if c.App != AppCLI || c.t3 != nil || c.Open != want || c.State != StateActive {
		t.Fatalf("a T3 Code session started in a terminal = %s", asJSON(t, c))
	}
	launcher := &fakeLauncher{focusOK: true}
	reply := Open(context.Background(), c, scanner.Processes, launcher)
	if !reply.Opened || reply.Message != "Switched to the Terminal tab that runs it." || !slices.Equal(launcher.calls, []string{"focus Terminal /dev/ttys004"}) {
		t.Errorf("reply %s calls %v, want a switch to its tab", asJSON(t, reply), launcher.calls)
	}
}

func TestScan_KeepsAT3CodeSessionOutsideAKnownTerminalAsAT3CodeRow(t *testing.T) {
	t3App := ProcessInfo{PID: 300, PPID: 1, Command: "/Applications/T3 Code (Beta).app/Contents/MacOS/T3 Code (Beta)"}
	for name, tc := range map[string]struct {
		table   []ProcessInfo
		command string
	}{
		"run by T3 Code":   {[]ProcessInfo{t3App, {PID: 4242, PPID: 300, Command: "claude"}}, t3DrivenClaude},
		"not in the table": {nil, "claude"},
		"on a tty no known app shows": {[]ProcessInfo{
			t3App,
			{PID: 500, PPID: 300, TTY: "/dev/ttys007", Command: "-zsh"},
			{PID: 4242, PPID: 500, TTY: "/dev/ttys007", Command: "claude"},
		}, "claude"},
		"run by a T3 Code server started in a terminal tab": {[]ProcessInfo{
			{PID: 400, PPID: 1, Command: "/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal"},
			{PID: 401, PPID: 400, TTY: "/dev/ttys004", Command: "/usr/bin/login"},
			{PID: 402, PPID: 401, TTY: "/dev/ttys004", Command: "-zsh"},
			{PID: 300, PPID: 402, TTY: "/dev/ttys004", Command: "t3"},
			{PID: 301, PPID: 300, TTY: "/dev/ttys004", Command: "/bin/sh"},
			{PID: 4242, PPID: 301, TTY: "/dev/ttys004", Command: "claude"},
		}, t3DrivenClaude},
		"command line unreadable": {[]ProcessInfo{
			{PID: 400, PPID: 1, Command: "/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal"},
			{PID: 401, PPID: 400, TTY: "/dev/ttys004", Command: "/usr/bin/login"},
			{PID: 4242, PPID: 401, TTY: "/dev/ttys004", Command: "claude"},
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c := byID(t, t3SessionScanner(t, tc.table, tc.command).Scan(context.Background(), ScanOptions{}), idSafari)

			if c.App != AppDesktop || c.Open != t3Route || c.t3 == nil || c.t3.process.PID != 4242 || c.process != nil {
				t.Errorf("a T3 Code session outside a known terminal = %s", asJSON(t, c))
			}
		})
	}
}

func TestT3Driven_ReadsTheInputFormat(t *testing.T) {
	for command, want := range map[string]bool{
		t3DrivenClaude:                       true,
		"claude --input-format=stream-json":  true,
		"claude --resume " + idSafari:        false,
		"claude --output-format stream-json": false,
	} {
		if got := t3Driven(command); got != want {
			t.Errorf("t3Driven(%q) = %v, want %v", command, got, want)
		}
	}
}

func TestEnvironmentValue_GivesNoneForANameSetTwice(t *testing.T) {
	if value, ok := environmentValue([]string{"T3CODE_THREAD_ID=a", "T3CODE_THREAD_ID=b"}, t3ThreadVar); ok {
		t.Errorf("a name set twice gave %q", value)
	}
}

func TestScan_AnOldT3CodeSessionIsDormantWhenNoProcessCanBeChecked(t *testing.T) {
	for name, tc := range map[string]struct {
		processes fakeProcesses
		sessions  bool
	}{
		"no sessions folder":   {fakeProcesses{}, false},
		"process read failure": {fakeProcesses{readFails: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			scanner, stores := testScanner(t, noSQLite, tc.processes)
			write(t, filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", idSafari+".jsonl"), lines(
				obj{"type": "user", "cwd": "/tmp/app", "entrypoint": "t3-code", "timestamp": "2026-11-07T08:00:00.000Z", "message": obj{"role": "user", "content": "Fix the build"}},
			))
			if tc.sessions {
				write(t, filepath.Join(stores.ClaudeDir, "sessions", "4242.json"), `{"pid":4242,"sessionId":"`+idSafari+`","kind":"interactive","entrypoint":"t3-code"}`)
			}
			scanner.Now = func() time.Time { return time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC) }

			if c := byID(t, scanner.Scan(context.Background(), ScanOptions{}), idSafari); c.App != AppDesktop || c.State != StateDormant {
				t.Errorf("a T3 Code session quiet for days = %s %s", c.App, c.State)
			}
		})
	}
}

func TestScan_ClosesAT3CodeCodexThreadNoProcessHolds(t *testing.T) {
	loaded, idle := "55555555-5555-4555-8555-555555555555", "66666666-6666-4666-8666-666666666666"
	scanner, stores := testScanner(t, fakeStores(t, map[string]string{
		"state_5.sqlite|FROM threads": `[
			{"id":"` + loaded + `","cwd":"/tmp/app","created_at_ms":1762500000000,"updated_at_ms":1762510000000,"originator":"T3 Code","source":"vscode","name":"Loaded"},
			{"id":"` + idle + `","cwd":"/tmp/app","created_at_ms":1762500000000,"updated_at_ms":1762510000000,"originator":"T3 Code","source":"vscode","name":"Closed"}
		]`,
	}), fakeProcesses{held: map[string]int{loaded + ".lock": 4242}})
	scanner.Now = func() time.Time { return time.UnixMilli(1762520000000) }
	write(t, filepath.Join(stores.CodexDir, "state_5.sqlite"), "")
	write(t, filepath.Join(stores.CodexDir, "thread-writer-locks", loaded+".lock"), "")

	view := scanner.Scan(context.Background(), ScanOptions{})

	if c := byID(t, view, loaded); !c.Live || c.State != StateActive || c.Open != t3Route {
		t.Errorf("a T3 Code thread a process holds = live %v state %s route %s", c.Live, c.State, asJSON(t, c.Open))
	}
	if c := byID(t, view, idle); c.Live || c.State != StateDormant {
		t.Errorf("a T3 Code thread no process holds = live %v state %s", c.Live, c.State)
	}
}

func TestOpen_RepliesWithoutALinkWhenT3CodesDatabaseCannotBeRead(t *testing.T) {
	for name, query := range map[string]SQLiteQuery{
		"no sqlite3": noSQLite,
		"too slow": func(ctx context.Context, _, _ string) ([]json.RawMessage, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := withT3(t, t3EnvironmentFixture, nil, nil)
			write(t, filepath.Join(home, "userdata", "statev2.sqlite"), "")
			saved := t3SQLite
			t3SQLite = query
			t.Cleanup(func() { t3SQLite = saved })
			launcher := &fakeLauncher{}

			reply := Open(context.Background(), t3Row(ToolClaude, 0), fakeProcesses{}, launcher)

			if reply.Opened || reply.Message != t3Unlinked || len(launcher.calls) != 0 {
				t.Errorf("reply %s calls %v", asJSON(t, reply), launcher.calls)
			}
		})
	}
}

func TestOpen_ReadsT3CodesDatabaseUnderARelativeHome(t *testing.T) {
	home := withT3(t, t3EnvironmentFixture, nil, nil)
	t3Database(t, home, t3ProviderThreads, t3ProviderThread("claudeAgent", "claudeAgent", idSafari, "thread-1", "2026-12-15T09:00:00.000Z"))
	t.Chdir(filepath.Dir(home))
	t.Setenv("T3CODE_HOME", filepath.Base(home))
	launcher := &fakeLauncher{}

	Open(context.Background(), t3Row(ToolClaude, 0), fakeProcesses{}, launcher)

	if want := "link t3code://threads/" + t3EnvironmentFixture + "/thread-1"; !slices.Equal(launcher.calls, []string{want}) {
		t.Errorf("calls %v, want %q", launcher.calls, want)
	}
}
