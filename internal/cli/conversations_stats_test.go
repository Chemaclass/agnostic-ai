package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

const (
	statsClaudeID = "44444444-4444-4444-8444-444444444444"
	statsQuietID  = "66666666-6666-4666-8666-666666666666"
	statsCodexID  = "55555555-5555-4555-8555-555555555555"
)

var statsNow = time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)

// statsHome is a temporary home with the tools' stores, and the
// folders its sessions ran in.
type statsHome struct {
	stores        conversations.Stores
	codexRollout  string
	claudeFolder  string
	codexFolder   string
	threadCreated time.Time
}

func newStatsHome(t *testing.T) *statsHome {
	t.Helper()
	home := realDir(t)
	return &statsHome{
		stores: conversations.Stores{
			Home: home, ClaudeDir: filepath.Join(home, ".claude"), CodexDir: filepath.Join(home, ".codex"),
			CursorDB: filepath.Join(home, "state.vscdb"), CursorDir: filepath.Join(home, ".cursor"),
		},
		claudeFolder:  filepath.Join(realDir(t), "shop"),
		codexFolder:   filepath.Join(realDir(t), "api"),
		threadCreated: statsNow.Add(-2 * time.Hour),
	}
}

// scanner reads the home with no sqlite3 but the Codex thread list, and
// no running process.
func (h *statsHome) scanner() *conversations.Scanner {
	return &conversations.Scanner{
		Stores:    h.stores,
		SQLite:    h.sqlite,
		Processes: stillProcesses{},
		Now:       func() time.Time { return statsNow },
	}
}

func (h *statsHome) sqlite(_ context.Context, path, query string) ([]json.RawMessage, error) {
	if h.codexRollout == "" || filepath.Base(path) != "state_5.sqlite" || !strings.Contains(query, "FROM threads") {
		return nil, errors.New("no sqlite3 here")
	}
	row, err := json.Marshal(map[string]any{
		"id": statsCodexID, "cwd": h.codexFolder, "originator": "codex-tui", "source": "cli", "name": "Ship the release",
		"created_at_ms": h.threadCreated.UnixMilli(), "updated_at_ms": statsNow.Add(-time.Hour).UnixMilli(), "rollout_path": h.codexRollout,
	})
	return []json.RawMessage{row}, err
}

func statsClaudeUsage(messageID, at string, in, read, write, out int64) map[string]any {
	return map[string]any{
		"type": "assistant", "timestamp": at,
		"message": map[string]any{"id": messageID, "model": "claude-opus-5-5", "role": "assistant",
			"content": []map[string]any{{"type": "text", "text": "Done."}},
			"usage":   map[string]any{"input_tokens": in, "cache_read_input_tokens": read, "cache_creation_input_tokens": write, "output_tokens": out}},
	}
}

func statsCodexTotal(at string, in, cached, out int64) map[string]any {
	usage := map[string]any{"input_tokens": in, "cached_input_tokens": cached, "output_tokens": out, "total_tokens": in + out}
	return map[string]any{"timestamp": at, "type": "event_msg", "payload": map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": usage, "last_token_usage": usage}}}
}

func appendJSONLines(t *testing.T, path string, values ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range values {
		line, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// claudeSession writes a Claude Code session in folder with the given
// usage lines, and returns its transcript.
func (h *statsHome) claudeSession(t *testing.T, id, folder, prompt string, usage ...map[string]any) string {
	t.Helper()
	writeClaudeSession(t, h.stores.ClaudeDir, id, folder, prompt)
	transcript := filepath.Join(h.stores.ClaudeDir, "projects", projectFolderName.ReplaceAllString(folder, "-"), id+".jsonl")
	appendJSONLines(t, transcript, usage...)
	return transcript
}

// codexThread writes the Codex thread's rollout with the given events.
func (h *statsHome) codexThread(t *testing.T, events ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(h.stores.CodexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.stores.CodexDir, "state_5.sqlite"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h.codexRollout = filepath.Join(h.stores.CodexDir, "sessions", "2026", "11", "07", "rollout-"+statsCodexID+".jsonl")
	appendJSONLines(t, h.codexRollout, events...)
}

// busyDay writes a Claude Code session with a subagent, a Claude Code
// session that used no tokens today, and a Codex thread.
func busyDay(t *testing.T) *statsHome {
	t.Helper()
	h := newStatsHome(t)
	transcript := h.claudeSession(t, statsClaudeID, h.claudeFolder, "Fix the parser",
		statsClaudeUsage("msg_1", "2026-11-07T09:00:00.000Z", 2, 1000, 30, 40),
		statsClaudeUsage("msg_1", "2026-11-07T09:00:00.000Z", 2, 1000, 30, 40),
		statsClaudeUsage("msg_2", "2026-11-07T10:00:00.000Z", 3, 2000, 0, 60),
	)
	subagent := filepath.Join(strings.TrimSuffix(transcript, ".jsonl"), "subagents", "agent-a1.jsonl")
	appendJSONLines(t, subagent, statsClaudeUsage("msg_a", "2026-11-07T09:30:00.000Z", 5, 400, 100, 20))
	h.claudeSession(t, statsQuietID, h.claudeFolder, "Read the old notes",
		statsClaudeUsage("msg_old", "2026-11-06T20:00:00.000Z", 9, 9, 9, 9),
	)
	h.codexThread(t,
		statsCodexTotal("2026-11-07T10:00:00.000Z", 500, 200, 50),
		statsCodexTotal("2026-11-07T11:00:00.000Z", 9000, 6000, 700),
	)
	return h
}

func runStats(t *testing.T, scanner *conversations.Scanner, asJSON bool) string {
	t.Helper()
	var out bytes.Buffer
	env := runEnv{runOutput: runOutput{Verbosity: levelDefault, Out: &out, Err: io.Discard}}
	if err := runConversationsStats(context.Background(), env, scanner, asJSON); err != nil {
		t.Fatalf("conversations stats: %v\n%s", err, out.String())
	}
	return out.String()
}

func TestConversationsStats_JSONListsEachSessionWithTodaysTokens(t *testing.T) {
	t.Parallel()
	h := busyDay(t)

	out := runStats(t, h.scanner(), true)

	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not one JSON object: %v\n%s", err, out)
	}
	want := map[string]any{
		"tokensSince":      "2026-11-07T00:00:00Z",
		"tokensTodayTotal": map[string]any{"input": 3010.0, "cacheRead": 9400.0, "cacheWrite": 130.0, "output": 820.0},
		"sessions": []any{
			map[string]any{
				"tool": "codex", "id": statsCodexID, "title": "Ship the release", "folder": h.codexFolder,
				"tokensToday": map[string]any{"input": 3000.0, "cacheRead": 6000.0, "cacheWrite": 0.0, "output": 700.0},
			},
			map[string]any{
				"tool": "claude", "id": statsClaudeID, "title": "Fix the parser", "folder": h.claudeFolder,
				"tokensToday": map[string]any{"input": 10.0, "cacheRead": 3400.0, "cacheWrite": 130.0, "output": 120.0},
			},
		},
	}
	gotText, _ := json.MarshalIndent(got, "", "  ")
	wantText, _ := json.MarshalIndent(want, "", "  ")
	if string(gotText) != string(wantText) {
		t.Errorf("stats JSON =\n%s\nwant\n%s", gotText, wantText)
	}
}

func TestConversationsStats_TotalsMatchTheListAPI(t *testing.T) {
	t.Parallel()
	h := busyDay(t)

	var stats conversationsStats
	if err := json.Unmarshal([]byte(runStats(t, h.scanner(), true)), &stats); err != nil {
		t.Fatal(err)
	}
	handler := &conversationsHandler{userLevel: true, scanner: h.scanner(), launcher: &recordingLauncher{}, logOut: io.Discard, proven: proveAll}
	get, decode := cpuListRequests(t, handler)
	view := decode(get(""))

	if view.TokensTodayTotal == nil || *view.TokensTodayTotal != stats.TokensTodayTotal || view.TokensSince != stats.TokensSince {
		t.Fatalf("stats total %+v since %q, API total %+v since %q", stats.TokensTodayTotal, stats.TokensSince, view.TokensTodayTotal, view.TokensSince)
	}
	apiRows := map[string]conversations.TokenCounts{}
	for _, row := range view.Conversations {
		if row.TokensToday != nil {
			apiRows[string(row.Tool)+":"+row.ID] = *row.TokensToday
		}
	}
	if len(apiRows) != len(stats.Sessions) {
		t.Fatalf("API lists %d sessions with tokens, stats %d", len(apiRows), len(stats.Sessions))
	}
	for _, session := range stats.Sessions {
		if api, ok := apiRows[string(session.Tool)+":"+session.ID]; !ok || api != session.TokensToday {
			t.Errorf("session %s:%s stats %+v, API %+v", session.Tool, session.ID, session.TokensToday, api)
		}
	}
}

func TestConversationsStats_TablePrintsOneLinePerSessionAndATotal(t *testing.T) {
	t.Parallel()
	h := busyDay(t)

	got := runStats(t, h.scanner(), false)

	want := "Tokens since 2026-11-07T00:00:00Z\n" +
		"TOOL   TOKENS  FOLDER            TITLE\n" +
		"codex    9.7K  api               Ship the release\n" +
		"claude   3.7K  shop              Fix the parser\n" +
		"total   13.4K\n"
	if got != want {
		t.Errorf("table =\n%s\nwant\n%s", got, want)
	}
}

func TestConversationsStats_TableFitsEightyColumns(t *testing.T) {
	t.Parallel()
	h := newStatsHome(t)
	folder := filepath.Join(realDir(t), "a-folder-name-far-longer-than-its-column")
	h.claudeSession(t, statsClaudeID, folder, strings.Repeat("Rewrite the parser for the new grammar ", 4),
		statsClaudeUsage("msg_1", "2026-11-07T09:00:00.000Z", 1, 12_400_000, 0, 1))

	out := runStats(t, h.scanner(), false)

	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if width := len([]rune(line)); width > 80 {
			t.Errorf("line of %d columns: %q", width, line)
		}
	}
	if !strings.Contains(out, "12.4M  a-folder-name...  Rewrite the parser") || !strings.Contains(out, "...\n") {
		t.Errorf("table does not shorten a long folder and title:\n%s", out)
	}
}

func TestConversationsStats_EmptyDayPrintsAnEmptyListAndSucceeds(t *testing.T) {
	t.Parallel()
	h := newStatsHome(t)
	h.claudeSession(t, statsQuietID, h.claudeFolder, "Read the old notes",
		statsClaudeUsage("msg_old", "2026-11-06T20:00:00.000Z", 9, 9, 9, 9))

	got := runStats(t, h.scanner(), true)
	want := `{
  "tokensSince": "2026-11-07T00:00:00Z",
  "tokensTodayTotal": {
    "input": 0,
    "cacheRead": 0,
    "cacheWrite": 0,
    "output": 0
  },
  "sessions": []
}
`
	if got != want {
		t.Errorf("empty day JSON =\n%s\nwant\n%s", got, want)
	}

	if table := runStats(t, h.scanner(), false); table != "No Claude Code or Codex session used tokens since 2026-11-07T00:00:00Z.\n" {
		t.Errorf("empty day table = %q", table)
	}
}

func TestConversationsStats_SpeaksOfTokensNotPrices(t *testing.T) {
	t.Parallel()
	cmd := newConversationsStatsCmd()
	if cmd.Flags().Lookup("cost") != nil {
		t.Error("stats has a --cost flag")
	}
	if cmd.Flags().Lookup("json") == nil {
		t.Error("stats has no --json flag")
	}
	help := strings.ToLower(cmd.Short + " " + cmd.Long)
	if !strings.Contains(help, "tokens") {
		t.Errorf("help does not speak of tokens: %q", help)
	}
	for _, word := range []string{"$", "usd", "cost"} {
		if strings.Contains(help, word) {
			t.Errorf("help speaks of %q: %q", word, help)
		}
	}
}

func TestCompactCount_MatchesTheWebClient(t *testing.T) {
	t.Parallel()
	for value, want := range map[int64]string{
		980: "980", 1000: "1K", 12_345: "12.3K", 458_100: "458K", 999_940: "1M", 12_400_000: "12.4M", 1_234_567_890: "1.2B",
	} {
		if got := compactCount(value); got != want {
			t.Errorf("compactCount(%d) = %q, want %q", value, got, want)
		}
	}
}
