package conversations

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScan_ReadsCursorAgainOnlyWhenItsFilesChangeOrTheResultIsOld(t *testing.T) {
	reads := 0
	stores := fakeStores(t, map[string]string{
		"state.vscdb|FROM composerHeaders": `[{"id":"88888888-8888-4888-8888-888888888888","workspace_id":"ws1","created_at":1700000000000,"recency":1700000000000,"name":"Old chat","folder":"/tmp/app","branch":""}]`,
		"state.vscdb|chosen(composerId)":   `[]`,
	})
	counting := func(ctx context.Context, path, query string) ([]json.RawMessage, error) {
		if strings.Contains(query, "FROM composerHeaders") {
			reads++
		}
		return stores(ctx, path, query)
	}
	scanner, paths := testScanner(t, counting, fakeProcesses{})
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	scanner.Now = func() time.Time { return now }
	write(t, paths.CursorDB, "")
	scan := func() int {
		t.Helper()
		view := scanner.Scan(context.Background(), ScanOptions{Query: "old chat"})
		if len(view.Conversations) != 1 || view.Conversations[0].Title != "Old chat" {
			t.Fatalf("view = %s", asJSON(t, view))
		}
		return reads
	}

	if scan(); scan() != 1 {
		t.Fatalf("an unchanged store is read once, read %d times", reads)
	}
	now = now.Add(freshSpan - time.Second)
	if scan() != 1 {
		t.Fatalf("a result from the same %s is kept, read %d times", freshSpan, reads)
	}
	now = now.Add(time.Second)
	if scan() != 2 {
		t.Fatalf("a result from the %s before is read again, read %d times", freshSpan, reads)
	}
	write(t, paths.CursorDB+"-wal", "a write Cursor has not folded in yet")
	if scan() != 3 {
		t.Fatalf("a changed store is read again, read %d times", reads)
	}
	if scanner.Scan(context.Background(), ScanOptions{Query: "old chat", Editor: "vscode"}); reads != 4 {
		t.Fatalf("another editor changes the routes, so the store is read again, read %d times", reads)
	}
}

func TestScan_DoesNotKeepAReadThatWasCanceled(t *testing.T) {
	reads := 0
	stores := fakeStores(t, map[string]string{"state.vscdb|FROM composerHeaders": `[]`})
	counting := func(ctx context.Context, path, query string) ([]json.RawMessage, error) {
		reads++
		return stores(ctx, path, query)
	}
	scanner, paths := testScanner(t, counting, fakeProcesses{})
	write(t, paths.CursorDB, "")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	scanner.Scan(canceled, ScanOptions{})
	scanner.Scan(context.Background(), ScanOptions{})

	if reads != 2 {
		t.Errorf("the scan after a canceled one reads the store again, read %d times", reads)
	}
}

func TestScan_GivesEachScanItsOwnRowsFromAKeptResult(t *testing.T) {
	stores := fakeStores(t, map[string]string{
		"state.vscdb|FROM composerHeaders": `[{"id":"88888888-8888-4888-8888-888888888888","workspace_id":"ws1","created_at":1700000000000,"recency":1700000000000,"name":"Old chat","folder":"/tmp/app","branch":""}]`,
		"state.vscdb|chosen(composerId)":   `[]`,
	})
	scanner, paths := testScanner(t, stores, fakeProcesses{})
	write(t, paths.CursorDB, "")

	first := scanner.Scan(context.Background(), ScanOptions{Query: "old chat"})
	first.Conversations[0].Title = "changed by the caller"
	second := scanner.Scan(context.Background(), ScanOptions{Query: "old chat"})

	if second.Conversations[0].Title != "Old chat" {
		t.Errorf("a kept row carried a caller's change: %q", second.Conversations[0].Title)
	}
}

func TestStamp_ChangesWhenAStoreOrTheMarksChange(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	scanner.MarksPath = filepath.Join(t.TempDir(), "conversation-marks.json")
	writeMarkedSession(t, stores, "11111111-1111-4111-8111-111111111111", "2026-11-07T11:00:00.000Z")
	before := scanner.Stamp()
	if again := scanner.Stamp(); again != before {
		t.Fatal("the stamp of unchanged files changed")
	}

	changes := map[string]func(){
		"a Claude Code session grows": func() {
			write(t, filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", "11111111-1111-4111-8111-111111111111.jsonl"), "{}\n{}\n")
		},
		"a Claude Code process reports its state": func() { write(t, filepath.Join(stores.ClaudeDir, "sessions", "412.json"), `{"status":"busy"}`) },
		"a new Claude Code session": func() {
			writeMarkedSession(t, stores, "22222222-2222-4222-8222-222222222222", "2026-11-07T11:30:00.000Z")
		},
		"Cursor writes to its log":     func() { write(t, stores.CursorDB+"-wal", "pending write") },
		"a Codex thread index appears": func() { write(t, filepath.Join(stores.CodexDir, "state_5.sqlite"), "x") },
		"a conversation is marked":     func() { write(t, scanner.MarksPath, "{}") },
	}
	for name, change := range changes {
		change()
		after := scanner.Stamp()
		if after == before {
			t.Errorf("%s: the stamp did not change", name)
		}
		before = after
	}
}

func TestStamp_ReadsLiveCursorFilesWhileScanIsLocked(t *testing.T) {
	scanner, stores := testScanner(t, noSQLite, fakeProcesses{})
	transcript := filepath.Join(stores.CursorDir, "running-chat.jsonl")
	write(t, transcript, "{}\n")
	scanner.cursor.setLiveTranscripts([]string{transcript})

	scanner.mu.Lock()
	defer scanner.mu.Unlock()
	done := make(chan string, 1)
	go func() { done <- scanner.Stamp() }()
	select {
	case stamp := <-done:
		if !strings.Contains(stamp, transcript) {
			t.Errorf("the stamp omitted live Cursor transcript %s", transcript)
		}
	case <-time.After(5 * time.Second):
		t.Error("stamping waited for the scan lock")
	}
}

func TestStamp_ChangesWhenANewSpanBegins(t *testing.T) {
	scanner, _ := testScanner(t, noSQLite, fakeProcesses{})
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	scanner.Now = func() time.Time { return now }
	before := scanner.Stamp()

	now = now.Add(freshSpan - time.Second)
	if scanner.Stamp() != before {
		t.Errorf("the stamp changed within one %s", freshSpan)
	}
	now = now.Add(time.Second)
	if scanner.Stamp() == before {
		t.Errorf("the stamp held into the next %s, so a process that ended would never show", freshSpan)
	}
}

func TestScan_SeesTheReplyARunningCursorAgentChatAddsToItsTranscript(t *testing.T) {
	agent := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	held := map[string]int{}
	scanner, store := cursorAgentScanner(t, terminalProcesses(4242, held, nil), agent)
	held[store(agent)] = 4242
	now := time.Now()
	scanner.Now = func() time.Time { return now }
	transcript := filepath.Join(scanner.Stores.CursorDir, "projects", "p1", "agent-transcripts", agent, agent+".jsonl")
	turn := []any{
		obj{"role": "user", "message": obj{"content": []obj{textPart("<user_query>Fix the CI job</user_query>")}}},
		obj{"role": "assistant", "message": obj{"content": []obj{textPart("Looking.")}}},
	}
	write(t, transcript, lines(turn...))
	scan := func() Conversation {
		return byID(t, scanner.Scan(context.Background(), ScanOptions{Within: []string{"/tmp/app"}}), agent)
	}
	scan()
	scan()
	before := scanner.Stamp()

	write(t, transcript, lines(append(turn, obj{"role": "assistant", "message": obj{"content": []obj{textPart("Fixed and tested.")}}})...))

	if scanner.Stamp() == before {
		t.Error("the stamp must change when a running chat's transcript grows")
	}
	if c := scan(); c.Reply != "Fixed and tested." {
		t.Errorf("a running chat's new reply must show before its store changes, actual %q", c.Reply)
	}
}
