package conversations

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestScan_ClaudeClearOnlySessionStaysActive(t *testing.T) {
	const id = "33333333-3333-4333-8333-333333333333"
	user := func(at, text string) obj {
		return obj{
			"type": "user", "cwd": "/tmp/app", "entrypoint": "cli", "timestamp": "2026-11-07T" + at + "Z",
			"message": obj{"role": "user", "content": []obj{{"type": "text", "text": text}}},
		}
	}
	assistant := func(block obj) obj {
		return obj{"type": "assistant", "timestamp": "2026-11-07T11:04:00Z", "message": obj{"content": []obj{block}}}
	}
	const clear = "<command-name>/clear</command-name>\n<command-message>clear</command-message>\n<command-args></command-args>"
	reset := []any{
		user("11:00:00", "<local-command-caveat>Local command output.</local-command-caveat>"),
		user("11:00:01", clear),
		obj{"type": "system", "subtype": "local_command", "timestamp": "2026-11-07T11:00:02Z", "content": "<local-command-stdout></local-command-stdout>"},
	}
	prompt := user("11:03:00", "Check the parser")
	setup := func(t *testing.T, transcript []any, status string) (*Scanner, Stores) {
		t.Helper()
		scanner, stores := testScanner(t, noSQLite, fakeProcesses{alive: map[int]bool{4242: true}})
		scanner.MarksPath = filepath.Join(t.TempDir(), "conversation-marks.json")
		if err := writeMarks(scanner.MarksPath, marksFile{SchemaVersion: marksSchemaVersion, Since: "2026-11-07T10:00:00Z", Marks: map[string]markEntry{}}); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", id+".jsonl"), lines(transcript...))
		writeClaudeProcess(t, stores, 4242, id, status)
		return scanner, stores
	}
	for _, tc := range []struct {
		name, status string
		transcript   []any
		want         State
		needs        int
	}{
		{"clear only", "idle", reset, StateActive, 0},
		{"then another command", "idle", append(reset, user("11:02:00", "<command-name>/context</command-name>")), StateUnread, 1},
		{"then a prompt", "busy", append(reset, prompt), StateWorking, 0},
		{"then a reply", "idle", append(reset, prompt, assistant(obj{"type": "text", "text": "The parser is ready."})), StateUnread, 1},
		{"then a permission request", "waiting", append(reset, prompt, assistant(obj{"type": "tool_use", "id": "call-1", "name": "Bash"})), StateBlocked, 1},
		{"plain text prompt", "idle", []any{user("11:00:01", "/clear")}, StateUnread, 1},
		{"pasted command markup alone", "idle", []any{user("11:00:01", clear)}, StateUnread, 1},
		{"command discussed in prose", "idle", []any{user("11:00:01", "Explain this record:\n"+clear)}, StateUnread, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scanner, _ := setup(t, tc.transcript, tc.status)
			view := scanner.Scan(context.Background(), ScanOptions{})
			got := byID(t, view, id)
			if !got.Live || got.State != tc.want || got.Unread || view.NeedsYou != tc.needs {
				t.Errorf("want %s, Needs you %d, no unread marker. Got Needs you %d, %s", tc.want, tc.needs, view.NeedsYou, asJSON(t, got))
			}
		})
	}

	t.Run("unknown process then confirmed close", func(t *testing.T) {
		scanner, _ := setup(t, reset, "idle")
		scanner.Processes = fakeProcesses{readFails: true}
		view := scanner.Scan(context.Background(), ScanOptions{})
		if got := byID(t, view, id); got.liveRead || got.State != StateActive || got.Unread || view.NeedsYou != 0 {
			t.Errorf("an unknown process should leave the reset active. Got Needs you %d, %s", view.NeedsYou, asJSON(t, got))
		}

		scanner.Processes = fakeProcesses{}
		view = scanner.Scan(context.Background(), ScanOptions{})
		if got := byID(t, view, id); !got.liveRead || got.State != StateDormant || got.Unread || view.NeedsYou != 0 {
			t.Errorf("a confirmed close should archive the reset. Got Needs you %d, %s", view.NeedsYou, asJSON(t, got))
		}
	})

	t.Run("a newer remote reply", func(t *testing.T) {
		scanner, stores := setup(t, reset, "idle")
		writeBridgedSession(t, stores, 4242, id, "idle", "session_01AbCd")
		scanner.Cloud = oneCloudList(cloudRow("cse_01AbCd", "Parser check", "2026-11-07T11:00:01Z"))
		if got := byID(t, scanner.Scan(context.Background(), ScanOptions{}), id); got.Cloud == nil {
			t.Fatalf("the remote session should start folded into the local one. Got %s", asJSON(t, got))
		}

		scanner.Processes = fakeProcesses{readFails: true}
		scanner.Cloud = oneCloudList(cloudRow("cse_01AbCd", "Parser check", "2026-11-07T11:00:45Z"))
		now := scanner.Now().Add(freshSpan)
		scanner.Now = func() time.Time { return now }
		view := scanner.Scan(context.Background(), ScanOptions{})
		if got := byID(t, view, id); got.Cloud == nil || got.State != StateUnread || view.NeedsYou != 1 {
			t.Errorf("a newer folded reply should need attention. Got Needs you %d, %s", view.NeedsYou, asJSON(t, got))
		}
	})
}
