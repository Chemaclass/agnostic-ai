package conversations

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// tokenZone is east of UTC, so local midnight falls on the UTC day before.
var tokenZone = time.FixedZone("UTC+2", 2*60*60)

var tokenNow = time.Date(2026, 12, 8, 10, 0, 0, 0, tokenZone)

const (
	beforeMidnight = "2026-12-07T21:59:59.000Z"
	afterMidnight  = "2026-12-07T22:00:01.000Z"
	todayStamp     = "2026-12-08T07:00:00.000Z"
	tokenCodexID   = "55555555-5555-4555-8555-555555555555"
)

func tokenScanner(t *testing.T, sqlite SQLiteQuery) (*Scanner, Stores) {
	t.Helper()
	scanner, stores := testScanner(t, sqlite, fakeProcesses{})
	scanner.Now = func() time.Time { return tokenNow }
	return scanner, stores
}

func usageLine(id, at string, in, read, write, out int64) obj {
	return obj{"type": "assistant", "timestamp": at, "message": obj{
		"id": id, "model": "claude-opus-5-5", "role": "assistant",
		"content": []obj{{"type": "text", "text": "Done."}},
		"usage":   obj{"input_tokens": in, "cache_read_input_tokens": read, "cache_creation_input_tokens": write, "output_tokens": out},
	}}
}

func claudeTranscriptPath(stores Stores, id string) string {
	return filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", id+".jsonl")
}

func writeTokenSession(t *testing.T, stores Stores, id, entrypoint string, turns ...any) string {
	t.Helper()
	first := obj{"type": "user", "cwd": "/tmp/app", "entrypoint": entrypoint, "timestamp": beforeMidnight, "message": obj{"role": "user", "content": "Fix the parser"}}
	path := claudeTranscriptPath(stores, id)
	write(t, path, lines(append([]any{first}, turns...)...))
	return path
}

func appendLines(t *testing.T, path string, values ...any) {
	t.Helper()
	appendText(t, path, lines(values...))
}

func appendText(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func filledView(t *testing.T, scanner *Scanner, opts ScanOptions) View {
	t.Helper()
	view := scanner.Scan(context.Background(), opts)
	scanner.FillTokens(&view)
	return view
}

func rowTokens(t *testing.T, scanner *Scanner, id string) *TokenCounts {
	t.Helper()
	return byID(t, filledView(t, scanner, ScanOptions{}), id).TokensToday
}

func wantTokens(t *testing.T, what string, got *TokenCounts, want TokenCounts) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s = %s, want %+v", what, asJSON(t, got), want)
	}
}

func TestClaudeTokensToday_CountsEachModelCallOnce(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	writeTokenSession(t, stores, idSafari, "cli",
		usageLine("msg_1", todayStamp, 3, 100, 20, 1),
		usageLine("msg_1", todayStamp, 3, 100, 20, 1),
		usageLine("msg_1", todayStamp, 3, 100, 20, 9),
		usageLine("msg_2", todayStamp, 1, 10, 0, 4),
	)

	wantTokens(t, "tokens of one call written on three lines", rowTokens(t, scanner, idSafari), TokenCounts{Input: 4, CacheRead: 110, CacheWrite: 20, Output: 13})
}

func TestClaudeTokensToday_LeavesOutTurnsBeforeLocalMidnight(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	writeTokenSession(t, stores, idSafari, "cli",
		usageLine("msg_late", beforeMidnight, 1000, 1000, 1000, 1000),
		usageLine("msg_early", afterMidnight, 1, 2, 3, 4),
	)

	wantTokens(t, "tokens since local midnight", rowTokens(t, scanner, idSafari), TokenCounts{Input: 1, CacheRead: 2, CacheWrite: 3, Output: 4})
}

func TestClaudeTokensToday_AddsSubagentFilesWrittenToday(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	transcript := writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_main", todayStamp, 1, 0, 0, 1))
	subagents := filepath.Join(strings.TrimSuffix(transcript, ".jsonl"), "subagents")
	write(t, filepath.Join(subagents, "agent-a1.jsonl"), lines(usageLine("msg_a", todayStamp, 10, 0, 0, 10)))
	write(t, filepath.Join(subagents, "workflows", "wf_x", "agent-b2.jsonl"), lines(usageLine("msg_b", todayStamp, 100, 0, 0, 100)))
	old := filepath.Join(subagents, "agent-old.jsonl")
	write(t, old, lines(usageLine("msg_old", todayStamp, 5000, 0, 0, 5000)))
	yesterday := tokenNow.Add(-24 * time.Hour)
	if err := os.Chtimes(old, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}

	wantTokens(t, "a session with its subagents", rowTokens(t, scanner, idSafari), TokenCounts{Input: 111, Output: 111})
}

func setModTime(t *testing.T, at time.Time, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// subagentSession writes a session with one subagent file, both quiet
// for ten minutes, and returns the subagents folder.
func subagentSession(t *testing.T, stores Stores, agent string) string {
	t.Helper()
	transcript := writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_main", todayStamp, 1, 0, 0, 1))
	subagents := filepath.Join(strings.TrimSuffix(transcript, ".jsonl"), "subagents")
	path := filepath.Join(subagents, agent)
	write(t, path, lines(usageLine("msg_a", todayStamp, 10, 0, 0, 10)))
	quiet := tokenNow.Add(-10 * time.Minute)
	for dir := filepath.Dir(path); dir != filepath.Dir(subagents); dir = filepath.Dir(dir) {
		setModTime(t, quiet, dir)
	}
	setModTime(t, quiet, path)
	return subagents
}

func TestFillTokens_CountsAQuietSubagentFileAgainWithinAMinute(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	subagents := subagentSession(t, stores, "agent-a1.jsonl")
	wantTokens(t, "a session with a quiet subagent", rowTokens(t, scanner, idSafari), TokenCounts{Input: 11, Output: 11})

	agent := filepath.Join(subagents, "agent-a1.jsonl")
	appendLines(t, agent, usageLine("msg_a2", todayStamp, 20, 0, 0, 20))
	setModTime(t, tokenNow.Add(-10*time.Minute), agent)
	wantTokens(t, "before the next full listing", rowTokens(t, scanner, idSafari), TokenCounts{Input: 11, Output: 11})

	scanner.Now = func() time.Time { return tokenNow.Add(time.Minute) }
	wantTokens(t, "a minute later", rowTokens(t, scanner, idSafari), TokenCounts{Input: 31, Output: 31})
}

func TestFillTokens_CountsANewSubagentFileOnTheNextFill(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	subagents := subagentSession(t, stores, "agent-a1.jsonl")
	wantTokens(t, "a session with one subagent", rowTokens(t, scanner, idSafari), TokenCounts{Input: 11, Output: 11})

	write(t, filepath.Join(subagents, "agent-b2.jsonl"), lines(usageLine("msg_b", todayStamp, 100, 0, 0, 100)))
	wantTokens(t, "a session with a second subagent", rowTokens(t, scanner, idSafari), TokenCounts{Input: 111, Output: 111})
}

func TestFillTokens_CountsANewWorkflowFileWithinAMinute(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	subagents := subagentSession(t, stores, filepath.Join("workflows", "wf_x", "agent-a1.jsonl"))
	wantTokens(t, "a session with a workflow subagent", rowTokens(t, scanner, idSafari), TokenCounts{Input: 11, Output: 11})

	write(t, filepath.Join(subagents, "workflows", "wf_x", "agent-b2.jsonl"), lines(usageLine("msg_b", todayStamp, 100, 0, 0, 100)))
	wantTokens(t, "before the next full listing", rowTokens(t, scanner, idSafari), TokenCounts{Input: 11, Output: 11})

	scanner.Now = func() time.Time { return tokenNow.Add(time.Minute) }
	wantTokens(t, "a minute later", rowTokens(t, scanner, idSafari), TokenCounts{Input: 111, Output: 111})
}

func TestFillTokens_ListsAgainAFolderChangedJustBeforeItsListing(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	subagents := subagentSession(t, stores, "agent-a1.jsonl")
	setModTime(t, tokenNow.Add(-time.Second), subagents)
	wantTokens(t, "a session with one subagent", rowTokens(t, scanner, idSafari), TokenCounts{Input: 11, Output: 11})

	write(t, filepath.Join(subagents, "agent-b2.jsonl"), lines(usageLine("msg_b", todayStamp, 100, 0, 0, 100)))
	setModTime(t, tokenNow.Add(-time.Second), subagents)
	wantTokens(t, "a file added in the same clock tick", rowTokens(t, scanner, idSafari), TokenCounts{Input: 111, Output: 111})
}

func TestFillTokens_DropsTheSubagentListingAtMidnight(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	subagentSession(t, stores, "agent-a1.jsonl")
	filledView(t, scanner, ScanOptions{})
	if len(scanner.tokens.listings) != 1 {
		t.Fatalf("listings after a fill = %d, want 1", len(scanner.tokens.listings))
	}

	scanner.Now = func() time.Time { return tokenNow.Add(24 * time.Hour) }
	filledView(t, scanner, ScanOptions{})
	if len(scanner.tokens.listings) != 0 || len(scanner.tokens.files) != 0 {
		t.Errorf("a new day keeps %d listings and %d read positions from yesterday", len(scanner.tokens.listings), len(scanner.tokens.files))
	}
}

func TestClaudeTokensToday_SkipsSyntheticAndAPIErrorLines(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	synthetic := usageLine("msg_s", todayStamp, 50, 50, 50, 50)
	synthetic["message"].(obj)["model"] = "<synthetic>"
	failed := usageLine("msg_e", todayStamp, 70, 70, 70, 70)
	failed["isApiErrorMessage"] = true
	writeTokenSession(t, stores, idSafari, "cli", synthetic, failed, usageLine("msg_ok", todayStamp, 1, 1, 1, 1))

	wantTokens(t, "tokens without synthetic and error lines", rowTokens(t, scanner, idSafari), TokenCounts{Input: 1, CacheRead: 1, CacheWrite: 1, Output: 1})
}

func TestClaudeTokensToday_SkipsALineLongerThanTheBuffer(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	long := usageLine("msg_long", todayStamp, 900, 900, 900, 900)
	long["message"].(obj)["content"] = []obj{{"type": "text", "text": strings.Repeat("x", maxTokenLine+1)}}
	path := writeTokenSession(t, stores, idSafari, "cli",
		usageLine("msg_1", todayStamp, 1, 0, 0, 1), long, usageLine("msg_2", todayStamp, 2, 0, 0, 2))

	wantTokens(t, "tokens around a long line", rowTokens(t, scanner, idSafari), TokenCounts{Input: 3, Output: 3})
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if cursor := scanner.tokens.files[path]; cursor == nil || cursor.offset != info.Size() {
		t.Fatalf("the read stopped before the end of %d bytes: %+v", info.Size(), cursor)
	}
	wantTokens(t, "tokens on the next read", rowTokens(t, scanner, idSafari), TokenCounts{Input: 3, Output: 3})
}

func codexTotalLine(at string, in, cached, out int64) obj {
	usage := obj{"input_tokens": in, "cached_input_tokens": cached, "cache_write_input_tokens": 0, "output_tokens": out, "reasoning_output_tokens": 0, "total_tokens": in + out}
	return obj{"timestamp": at, "type": "event_msg", "payload": obj{"type": "token_count", "info": obj{"total_token_usage": usage, "last_token_usage": usage}}}
}

func codexTokenScanner(t *testing.T, created time.Time, events ...any) (*Scanner, Stores) {
	t.Helper()
	var stores Stores
	rollout := ""
	threads := func(_ context.Context, path, query string) ([]json.RawMessage, error) {
		if filepath.Base(path) != "state_5.sqlite" || !strings.Contains(query, "FROM threads") {
			return nil, errNoSQLite
		}
		row, _ := json.Marshal(obj{
			"id": tokenCodexID, "cwd": "/tmp/app", "originator": "codex-tui", "source": "cli", "name": "Parser fix",
			"created_at_ms": created.UnixMilli(), "updated_at_ms": tokenNow.Add(-time.Hour).UnixMilli(), "rollout_path": rollout,
		})
		return []json.RawMessage{row}, nil
	}
	scanner, stores := tokenScanner(t, threads)
	rollout = filepath.Join(stores.CodexDir, "sessions", "2026", "12", "08", "rollout-"+tokenCodexID+".jsonl")
	write(t, filepath.Join(stores.CodexDir, "state_5.sqlite"), "")
	write(t, rollout, lines(events...))
	return scanner, stores
}

func TestCodexTokensToday_IsTheGrowthOfTheRunningTotalSinceMidnight(t *testing.T) {
	scanner, _ := codexTokenScanner(t, tokenNow.Add(-48*time.Hour),
		codexTotalLine("2026-12-07T10:00:00.000Z", 100, 60, 10),
		codexTotalLine(beforeMidnight, 1000, 600, 100),
		obj{"timestamp": afterMidnight, "type": "event_msg", "payload": obj{"type": "token_count", "info": nil}},
		codexTotalLine(afterMidnight, 1500, 900, 150),
		codexTotalLine(todayStamp, 3000, 2000, 300),
	)

	wantTokens(t, "a thread started before today", rowTokens(t, scanner, tokenCodexID), TokenCounts{Input: 600, CacheRead: 1400, Output: 200})

	scanner, _ = codexTokenScanner(t, tokenNow.Add(-2*time.Hour),
		codexTotalLine(afterMidnight, 500, 200, 50),
		codexTotalLine(todayStamp, 800, 300, 90),
	)
	wantTokens(t, "a thread started today", rowTokens(t, scanner, tokenCodexID), TokenCounts{Input: 500, CacheRead: 300, Output: 90})
}

func TestFillTokens_CountsOnlyWhatWasAppended(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	path := writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_1", todayStamp, 1, 0, 0, 10))
	wantTokens(t, "first read", rowTokens(t, scanner, idSafari), TokenCounts{Input: 1, Output: 10})

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rewritten := strings.Replace(string(data), `"output_tokens":10`, `"output_tokens":90`, 1)
	if err := os.WriteFile(path, []byte(rewritten), 0o644); err != nil {
		t.Fatal(err)
	}
	appendLines(t, path, usageLine("msg_2", todayStamp, 2, 0, 0, 20))
	wantTokens(t, "a read after an append", rowTokens(t, scanner, idSafari), TokenCounts{Input: 3, Output: 30})

	writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_3", todayStamp, 5, 0, 0, 5))
	wantTokens(t, "a read of a shorter file", rowTokens(t, scanner, idSafari), TokenCounts{Input: 5, Output: 5})
}

func TestFillTokens_StartsAgainAtMidnight(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	path := writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_1", todayStamp, 1, 0, 0, 1))
	quiet := "33333333-3333-4333-8333-333333333333"
	writeTokenSession(t, stores, quiet, "cli", usageLine("msg_q", todayStamp, 7, 0, 0, 7))
	if view := filledView(t, scanner, ScanOptions{}); view.TokensTodayTotal == nil || view.TokensSince != "2026-12-08T00:00:00+02:00" {
		t.Fatalf("today's total = %s since %q", asJSON(t, view.TokensTodayTotal), view.TokensSince)
	}

	scanner.Now = func() time.Time { return tokenNow.Add(24 * time.Hour) }
	appendLines(t, path, usageLine("msg_2", "2026-12-09T07:00:00.000Z", 20, 0, 0, 20))
	view := filledView(t, scanner, ScanOptions{})

	wantTokens(t, "the new day's tokens", byID(t, view, idSafari).TokensToday, TokenCounts{Input: 20, Output: 20})
	if row := byID(t, view, quiet); row.TokensToday != nil {
		t.Errorf("a session quiet since yesterday shows tokens: %s", asJSON(t, row.TokensToday))
	}
	wantTokens(t, "the new day's total", view.TokensTodayTotal, TokenCounts{Input: 20, Output: 20})
	if view.TokensSince != "2026-12-09T00:00:00+02:00" {
		t.Errorf("tokens since %q, want the new midnight", view.TokensSince)
	}
}

func TestFillTokens_CountsALineOnceItsNewlineIsWritten(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	path := writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_1", todayStamp, 1, 0, 0, 1))
	whole := lines(usageLine("msg_2", todayStamp, 2, 0, 0, 2))
	half := len(whole) / 2
	appendText(t, path, whole[:half])
	wantTokens(t, "tokens with half a line written", rowTokens(t, scanner, idSafari), TokenCounts{Input: 1, Output: 1})

	appendText(t, path, whole[half:])
	wantTokens(t, "tokens once the line is whole", rowTokens(t, scanner, idSafari), TokenCounts{Input: 3, Output: 3})
	wantTokens(t, "tokens on the next read", rowTokens(t, scanner, idSafari), TokenCounts{Input: 3, Output: 3})
}

func TestFillTokens_RunsAlongsideAnotherRefresh(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	path := writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_0", todayStamp, 1, 0, 0, 1))
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for range 20 {
				view := scanner.Scan(context.Background(), ScanOptions{})
				scanner.FillTokens(&view)
			}
		})
	}
	for i := range 20 {
		appendLines(t, path, usageLine(fmt.Sprintf("msg_%d", i+1), todayStamp, 1, 0, 0, 1))
	}
	wg.Wait()

	wantTokens(t, "tokens after refreshes side by side", rowTokens(t, scanner, idSafari), TokenCounts{Input: 21, Output: 21})
}

func TestFillTokens_TotalCoversRowsOffThePageAndOtherTools(t *testing.T) {
	scanner, stores := codexTokenScanner(t, tokenNow.Add(-2*time.Hour), codexTotalLine(todayStamp, 100, 0, 10))
	writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_1", todayStamp, 1, 2, 3, 4))
	writeTokenSession(t, stores, "22222222-2222-4222-8222-222222222222", "sdk-cli", usageLine("msg_sdk", todayStamp, 500, 500, 500, 500))

	view := filledView(t, scanner, ScanOptions{Tool: ToolCodex})

	if len(view.Conversations) != 1 || view.Conversations[0].ID != tokenCodexID {
		t.Fatalf("the Codex filter lists %v", idsOf(view))
	}
	wantTokens(t, "the total under a Codex filter", view.TokensTodayTotal, TokenCounts{Input: 101, CacheRead: 2, CacheWrite: 3, Output: 14})
}

func TestFillTokens_GivesNoFigureWithoutALocalRecord(t *testing.T) {
	scanner, stores := tokenScanner(t, noSQLite)
	scanner.Cloud = oneCloudList(cloudRow("cse_01Tokens", "Plan the release", todayStamp))
	writeTokenSession(t, stores, idSafari, "cli", usageLine("msg_1", todayStamp, 1, 0, 0, 1))
	quiet := "33333333-3333-4333-8333-333333333333"
	writeTokenSession(t, stores, quiet, "cli", usageLine("msg_old", beforeMidnight, 9, 9, 9, 9))
	old := claudeTranscriptPath(stores, quiet)
	yesterday := tokenNow.Add(-24 * time.Hour)
	if err := os.Chtimes(old, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}

	view := filledView(t, scanner, ScanOptions{})

	if row := byID(t, view, "cse_01Tokens"); row.TokensToday != nil {
		t.Errorf("a cloud row shows tokens: %s", asJSON(t, row.TokensToday))
	}
	if row := byID(t, view, quiet); row.TokensToday != nil {
		t.Errorf("a session with no turn today shows tokens: %s", asJSON(t, row.TokensToday))
	}
	wantTokens(t, "the total", view.TokensTodayTotal, TokenCounts{Input: 1, Output: 1})
}

func TestFillTokens_GivesNoFigureToACursorChat(t *testing.T) {
	chat := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	scanner, store := cursorAgentScanner(t, fakeProcesses{}, chat)
	scanner.Now = func() time.Time { return tokenNow }
	writeTokenSession(t, scanner.Stores, idSafari, "cli", usageLine("msg_1", todayStamp, 1, 0, 0, 1))
	recent := tokenNow.Add(-time.Hour)
	if err := os.Chtimes(store(chat), recent, recent); err != nil {
		t.Fatal(err)
	}

	view := filledView(t, scanner, ScanOptions{})

	if row := byID(t, view, chat); row.TokensToday != nil {
		t.Errorf("a Cursor chat shows tokens: %s", asJSON(t, row.TokensToday))
	}
	wantTokens(t, "the total", view.TokensTodayTotal, TokenCounts{Input: 1, Output: 1})
}

// codexSpawnThread is a Codex thread in a store with subagents: a row
// when it has no parent, or when listed is set, and a subagent thread
// of its parent when it has one.
type codexSpawnThread struct {
	id, parent string
	listed     bool
	// source replaces the thread_spawn source a subagent thread has.
	source string
	// rolloutOf names the thread whose rollout this one shares.
	rolloutOf string
	updated   time.Time
	events    []any
}

func codexSpawnRollout(stores Stores, id string) string {
	return filepath.Join(stores.CodexDir, "sessions", "2026", "12", "08", "rollout-"+id+".jsonl")
}

func codexSpawnScanner(t *testing.T, threads ...codexSpawnThread) *Scanner {
	t.Helper()
	var users, workers []json.RawMessage
	sqlite := func(_ context.Context, path, query string) ([]json.RawMessage, error) {
		switch {
		case filepath.Base(path) != "state_5.sqlite":
		case strings.Contains(query, "thread_source = 'subagent'"):
			return workers, nil
		case strings.Contains(query, "thread_source = 'user'"):
			return users, nil
		}
		return nil, errNoSQLite
	}
	scanner, stores := tokenScanner(t, sqlite)
	write(t, filepath.Join(stores.CodexDir, "state_5.sqlite"), "")
	for _, thread := range threads {
		rollout := codexSpawnRollout(stores, thread.id)
		if thread.rolloutOf != "" {
			rollout = codexSpawnRollout(stores, thread.rolloutOf)
		} else {
			write(t, rollout, lines(thread.events...))
		}
		updated := thread.updated
		if updated.IsZero() {
			updated = tokenNow.Add(-time.Hour)
		}
		if updated.Before(tokenNow.Add(-12 * time.Hour)) {
			setModTime(t, updated, rollout)
		}
		if thread.parent == "" || thread.listed {
			row, _ := json.Marshal(obj{
				"id": thread.id, "cwd": "/tmp/app", "originator": "codex-tui", "source": "cli", "name": "Parser fix",
				"created_at_ms": tokenNow.Add(-48 * time.Hour).UnixMilli(), "updated_at_ms": updated.UnixMilli(), "rollout_path": rollout,
			})
			users = append(users, row)
		}
		if thread.parent != "" {
			source, _ := json.Marshal(obj{"subagent": obj{"thread_spawn": obj{"parent_thread_id": thread.parent}}})
			if thread.source != "" {
				source = []byte(thread.source)
			}
			row, _ := json.Marshal(obj{"id": thread.id, "source": string(source), "rollout_path": rollout, "updated_at_ms": updated.UnixMilli()})
			workers = append(workers, row)
		}
	}
	return scanner
}

const (
	tokenChildID      = "66666666-6666-4666-8666-666666666666"
	tokenGrandchildID = "77777777-7777-4777-8777-777777777777"
	tokenRestartedID  = "88888888-8888-4888-8888-888888888888"
	tokenLoneID       = "99999999-9999-4999-8999-999999999999"
)

func TestCodexTokensToday_AddsEveryThreadBelowInTheSpawnChain(t *testing.T) {
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(beforeMidnight, 1000, 600, 100), codexTotalLine(todayStamp, 1500, 900, 150)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, events: []any{codexTotalLine(todayStamp, 100, 0, 10)}},
		codexSpawnThread{id: tokenGrandchildID, parent: tokenChildID, events: []any{codexTotalLine(beforeMidnight, 50, 0, 5), codexTotalLine(todayStamp, 80, 20, 9)}},
		codexSpawnThread{id: tokenRestartedID, parent: tokenCodexID, events: []any{codexTotalLine(beforeMidnight, 500, 0, 50), codexTotalLine(todayStamp, 100, 0, 10)}},
		codexSpawnThread{id: tokenLoneID, events: []any{codexTotalLine(todayStamp, 7, 0, 7)}},
	)

	view := filledView(t, scanner, ScanOptions{})

	wantTokens(t, "the parent with two levels of subagents", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 310, CacheRead: 320, Output: 64})
	wantTokens(t, "a thread with no subagents", byID(t, view, tokenLoneID).TokensToday, TokenCounts{Input: 7, Output: 7})
	wantTokens(t, "the total", view.TokensTodayTotal, TokenCounts{Input: 317, CacheRead: 320, Output: 71})
}

func TestFillTokens_CountsASubagentThreadListedAsItsOwnRowOnce(t *testing.T) {
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, listed: true, events: []any{codexTotalLine(todayStamp, 20, 0, 2)}},
	)

	for range 2 {
		view := filledView(t, scanner, ScanOptions{})

		wantTokens(t, "the parent", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 1020, Output: 102})
		wantTokens(t, "the subagent's own row", byID(t, view, tokenChildID).TokensToday, TokenCounts{Input: 20, Output: 2})
		wantTokens(t, "the total", view.TokensTodayTotal, TokenCounts{Input: 1020, Output: 102})
	}
}

func TestCodexTokensToday_StopsOnACycleInTheParentLinks(t *testing.T) {
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, events: []any{codexTotalLine(todayStamp, 20, 0, 2)}},
		codexSpawnThread{id: tokenGrandchildID, parent: tokenRestartedID, events: []any{codexTotalLine(todayStamp, 300, 0, 30)}},
		codexSpawnThread{id: tokenRestartedID, parent: tokenGrandchildID, events: []any{codexTotalLine(todayStamp, 400, 0, 40)}},
	)

	view := filledView(t, scanner, ScanOptions{})

	wantTokens(t, "the parent", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 1020, Output: 102})
	wantTokens(t, "the total", view.TokensTodayTotal, TokenCounts{Input: 1020, Output: 102})
}

func TestCodexTokensToday_CountsASubagentThatWorksWhileItsParentIsQuiet(t *testing.T) {
	yesterday := tokenNow.Add(-24 * time.Hour)
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, updated: yesterday, events: []any{codexTotalLine(beforeMidnight, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, events: []any{codexTotalLine(beforeMidnight, 10, 0, 1), codexTotalLine(todayStamp, 30, 0, 3)}},
	)

	wantTokens(t, "the quiet parent", rowTokens(t, scanner, tokenCodexID), TokenCounts{Input: 20, Output: 2})
}

func TestCodexTokensToday_AddsTheLinkedThreadsBesideASubagentWithNoParentLink(t *testing.T) {
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, events: []any{codexTotalLine(todayStamp, 20, 0, 2)}},
		codexSpawnThread{id: tokenGrandchildID, parent: tokenCodexID, source: `{"subagent":"review"}`, events: []any{codexTotalLine(todayStamp, 300, 0, 30)}},
	)

	view := filledView(t, scanner, ScanOptions{})

	wantTokens(t, "the parent", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 1020, Output: 102})
	if count := byID(t, view, tokenCodexID).WorkingSubagents; count == nil || *count != 0 {
		t.Errorf("a subagent with no parent link hid the working count: %v", count)
	}
}

func TestFillTokens_NeverOpensASubagentRolloutNotWrittenToday(t *testing.T) {
	yesterday := tokenNow.Add(-24 * time.Hour)
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, updated: yesterday, events: []any{codexTotalLine(beforeMidnight, 500, 0, 50)}},
	)

	wantTokens(t, "the parent", rowTokens(t, scanner, tokenCodexID), TokenCounts{Input: 1000, Output: 100})
	if cursor := scanner.tokens.files[codexSpawnRollout(scanner.Stores, tokenChildID)]; cursor != nil {
		t.Errorf("a subagent rollout last written yesterday was read to offset %d", cursor.offset)
	}
}

func TestCodexTokensToday_CountsARolloutNamedTwiceOnce(t *testing.T) {
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, events: []any{codexTotalLine(todayStamp, 20, 0, 2)}},
		codexSpawnThread{id: tokenGrandchildID, parent: tokenCodexID, rolloutOf: tokenChildID},
		codexSpawnThread{id: tokenRestartedID, parent: tokenChildID, rolloutOf: tokenCodexID},
	)

	view := filledView(t, scanner, ScanOptions{})

	wantTokens(t, "the parent", byID(t, view, tokenCodexID).TokensToday, TokenCounts{Input: 1020, Output: 102})
	wantTokens(t, "the total", view.TokensTodayTotal, TokenCounts{Input: 1020, Output: 102})
}

func TestCodexTokensToday_AddsEveryThreadOfADeepChain(t *testing.T) {
	const depth = 700
	threads := []codexSpawnThread{{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}}}
	parent := tokenCodexID
	for level := range depth {
		id := fmt.Sprintf("c0dec0de-%04x-4000-8000-000000000000", level+1)
		threads = append(threads, codexSpawnThread{id: id, parent: parent, events: []any{codexTotalLine(todayStamp, 1, 0, 1)}})
		parent = id
	}
	scanner := codexSpawnScanner(t, threads...)

	wantTokens(t, "the top of the chain", rowTokens(t, scanner, tokenCodexID), TokenCounts{Input: 1000 + depth, Output: 100 + depth})
}

func TestFillTokens_RunsAlongsideAnotherRefreshOverACodexChain(t *testing.T) {
	scanner := codexSpawnScanner(t,
		codexSpawnThread{id: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1000, 0, 100)}},
		codexSpawnThread{id: tokenChildID, parent: tokenCodexID, events: []any{codexTotalLine(todayStamp, 1, 0, 1)}},
		codexSpawnThread{id: tokenGrandchildID, parent: tokenChildID, events: []any{codexTotalLine(todayStamp, 1, 0, 1)}},
	)
	child, grandchild := codexSpawnRollout(scanner.Stores, tokenChildID), codexSpawnRollout(scanner.Stores, tokenGrandchildID)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 30 {
				view := scanner.Scan(context.Background(), ScanOptions{})
				scanner.FillTokens(&view)
			}
		})
	}
	for i := range 30 {
		appendLines(t, child, codexTotalLine(todayStamp, int64(i+2), 0, int64(i+2)))
		appendLines(t, grandchild, codexTotalLine(todayStamp, int64(i+2), 0, int64(i+2)))
	}
	wg.Wait()

	wantTokens(t, "the chain after refreshes side by side", rowTokens(t, scanner, tokenCodexID), TokenCounts{Input: 1062, Output: 162})
}
