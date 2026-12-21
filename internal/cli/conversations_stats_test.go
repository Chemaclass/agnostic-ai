package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

const (
	statsClaudeID = "44444444-4444-4444-8444-444444444444"
	statsQuietID  = "66666666-6666-4666-8666-666666666666"
	statsHiddenID = "77777777-7777-4777-8777-777777777777"
	statsCodexID  = "55555555-5555-4555-8555-555555555555"
	statsChildID  = "88888888-8888-4888-8888-888888888888"
)

var statsNow = time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)

// statsThread is a Codex thread in the fake thread index: a row of its
// own, and a subagent thread of its parent when it has one.
type statsThread struct {
	id, parent, name, rollout string
}

// statsHome is a temporary home with the tools' stores, and the
// folders its sessions ran in.
type statsHome struct {
	stores       conversations.Stores
	claudeFolder string
	codexFolder  string
	// marksPath is the marks file the scanners read; empty reads none.
	marksPath string
	threads   []statsThread
	// indexErr is what reading the Codex thread index answers.
	indexErr error
}

func newStatsHome(t *testing.T) *statsHome {
	t.Helper()
	home := realDir(t)
	return &statsHome{
		stores: conversations.Stores{
			Home: home, ClaudeDir: filepath.Join(home, ".claude"), CodexDir: filepath.Join(home, ".codex"),
			CursorDB: filepath.Join(home, "state.vscdb"), CursorDir: filepath.Join(home, ".cursor"),
		},
		claudeFolder: filepath.Join(realDir(t), "shop"),
		codexFolder:  filepath.Join(realDir(t), "api"),
	}
}

// scanner reads the home with no sqlite3 but the Codex thread index,
// and no running process.
func (h *statsHome) scanner() *conversations.Scanner {
	return &conversations.Scanner{
		Stores:    h.stores,
		SQLite:    h.sqlite,
		Processes: stillProcesses{},
		Now:       func() time.Time { return statsNow },
		MarksPath: h.marksPath,
	}
}

func (h *statsHome) sqlite(_ context.Context, path, query string) ([]json.RawMessage, error) {
	if filepath.Base(path) != "state_5.sqlite" {
		return nil, errors.New("no sqlite3 here")
	}
	updated := statsNow.Add(-time.Hour).UnixMilli()
	var rows []json.RawMessage
	for _, thread := range h.threads {
		var row map[string]any
		switch {
		case strings.Contains(query, "thread_source = 'user'"):
			if h.indexErr != nil {
				return nil, h.indexErr
			}
			row = map[string]any{
				"id": thread.id, "cwd": h.codexFolder, "originator": "codex-tui", "source": "cli", "name": thread.name,
				"created_at_ms": statsNow.Add(-2 * time.Hour).UnixMilli(), "updated_at_ms": updated, "rollout_path": thread.rollout,
			}
		case strings.Contains(query, "thread_source = 'subagent'"):
			if thread.parent == "" {
				continue
			}
			source, err := json.Marshal(map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"parent_thread_id": thread.parent}}})
			if err != nil {
				return nil, err
			}
			row = map[string]any{"id": thread.id, "source": string(source), "rollout_path": thread.rollout, "updated_at_ms": updated}
		default:
			return nil, errors.New("no sqlite3 here")
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		rows = append(rows, raw)
	}
	return rows, nil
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
// usage lines, last written half an hour before statsNow, and returns
// its transcript.
func (h *statsHome) claudeSession(t *testing.T, id, folder, prompt string, usage ...map[string]any) string {
	t.Helper()
	writeClaudeSession(t, h.stores.ClaudeDir, id, folder, prompt)
	transcript := filepath.Join(h.stores.ClaudeDir, "projects", projectFolderName.ReplaceAllString(folder, "-"), id+".jsonl")
	appendJSONLines(t, transcript, usage...)
	written := statsNow.Add(-30 * time.Minute)
	if err := os.Chtimes(transcript, written, written); err != nil {
		t.Fatal(err)
	}
	return transcript
}

// codexThread writes a Codex thread's rollout with the given events and
// adds it to the thread index.
func (h *statsHome) codexThread(t *testing.T, id, parent, name string, events ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(h.stores.CodexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.stores.CodexDir, "state_5.sqlite"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	rollout := filepath.Join(h.stores.CodexDir, "sessions", "2026", "11", "07", "rollout-"+id+".jsonl")
	appendJSONLines(t, rollout, events...)
	h.threads = append(h.threads, statsThread{id: id, parent: parent, name: name, rollout: rollout})
}

// busyDay writes a Claude Code session with a subagent, a Claude Code
// session that used no tokens today, and a Codex thread with a subagent
// thread that is also listed as its own row.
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
	h.codexThread(t, statsCodexID, "", "Ship the release",
		statsCodexTotal("2026-11-07T10:00:00.000Z", 500, 200, 50),
		statsCodexTotal("2026-11-07T11:00:00.000Z", 9000, 6000, 700),
	)
	h.codexThread(t, statsChildID, statsCodexID, "Check the tests",
		statsCodexTotal("2026-11-07T10:30:00.000Z", 200, 0, 20),
	)
	return h
}

// runStats runs the command and returns its output and its errors.
func runStats(t *testing.T, scanner *conversations.Scanner, asJSON bool) (string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	env := runEnv{runOutput: runOutput{Verbosity: levelDefault, Out: &out, Err: &errOut}}
	if err := runConversationsStats(context.Background(), env, scanner, asJSON); err != nil {
		t.Fatalf("conversations stats: %v\n%s", err, out.String())
	}
	return out.String(), errOut.String()
}

func decodeStats(t *testing.T, out string) conversationsStats {
	t.Helper()
	var stats conversationsStats
	if err := json.Unmarshal([]byte(out), &stats); err != nil {
		t.Fatalf("output is not one JSON object: %v\n%s", err, out)
	}
	return stats
}

func TestConversationsStats_JSONListsEachSessionWithTodaysTokens(t *testing.T) {
	t.Parallel()
	h := busyDay(t)

	out, errOut := runStats(t, h.scanner(), true)

	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not one JSON object: %v\n%s", err, out)
	}
	if errOut != "" {
		t.Errorf("errors with every store read: %q", errOut)
	}
	tools, _ := got["tools"].([]any)
	if len(tools) != 2 {
		t.Errorf("tools = %v, want the Claude Code and Codex stores", got["tools"])
	}
	delete(got, "tools")
	want := map[string]any{
		"tokensSince":      "2026-11-07T00:00:00Z",
		"tokensTodayTotal": map[string]any{"input": 3210.0, "cacheRead": 9400.0, "cacheWrite": 130.0, "output": 840.0},
		"sessions": []any{
			map[string]any{
				"tool": "codex", "id": statsCodexID, "title": "Ship the release", "folder": h.codexFolder,
				"tokensToday": map[string]any{"input": 3200.0, "cacheRead": 6000.0, "cacheWrite": 0.0, "output": 720.0},
			},
			map[string]any{
				"tool": "claude", "id": statsClaudeID, "title": "Fix the parser", "folder": h.claudeFolder,
				"tokensToday": map[string]any{"input": 10.0, "cacheRead": 3400.0, "cacheWrite": 130.0, "output": 120.0},
			},
			map[string]any{
				"tool": "codex", "id": statsChildID, "title": "Check the tests", "folder": h.codexFolder,
				"tokensToday": map[string]any{"input": 200.0, "cacheRead": 0.0, "cacheWrite": 0.0, "output": 20.0},
			},
		},
	}
	gotText, _ := json.MarshalIndent(got, "", "  ")
	wantText, _ := json.MarshalIndent(want, "", "  ")
	if string(gotText) != string(wantText) {
		t.Errorf("stats JSON =\n%s\nwant\n%s", gotText, wantText)
	}
}

// writeMarks hides one Claude Code session and names another.
func (h *statsHome) writeMarks(t *testing.T) []byte {
	t.Helper()
	h.marksPath = filepath.Join(realDir(t), "agnostic-ai", "conversation-marks.json")
	marks := `{"schemaVersion":"conversation-marks/v1","since":"2026-11-01T00:00:00Z","marks":{` +
		`"claude:` + statsHiddenID + `":{"hiddenAt":"2026-11-07T11:45:00Z"},` +
		`"claude:` + statsClaudeID + `":{"title":"Parser rewrite"}}}` + "\n"
	if err := os.MkdirAll(filepath.Dir(h.marksPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.marksPath, []byte(marks), 0o600); err != nil {
		t.Fatal(err)
	}
	return []byte(marks)
}

func TestConversationsStats_MatchesTheListAPI(t *testing.T) {
	t.Parallel()
	h := busyDay(t)
	h.claudeSession(t, statsHiddenID, h.claudeFolder, "Hidden work",
		statsClaudeUsage("msg_h", "2026-11-07T09:00:00.000Z", 1, 50_000, 0, 1))
	h.writeMarks(t)

	out, _ := runStats(t, h.scanner(), true)
	stats := decodeStats(t, out)
	handler := &conversationsHandler{userLevel: true, scanner: h.scanner(), launcher: &recordingLauncher{}, logOut: io.Discard, proven: proveAll}
	get, decode := cpuListRequests(t, handler)
	view := decode(get(""))

	if view.TokensTodayTotal == nil || *view.TokensTodayTotal != stats.TokensTodayTotal || view.TokensSince != stats.TokensSince {
		t.Fatalf("stats total %+v since %q, API total %+v since %q", stats.TokensTodayTotal, stats.TokensSince, view.TokensTodayTotal, view.TokensSince)
	}
	api := map[string]conversationsStatsRow{}
	for _, row := range view.Conversations {
		if row.TokensToday != nil {
			api[string(row.Tool)+":"+row.ID] = conversationsStatsRow{Tool: row.Tool, ID: row.ID, Title: row.Title, Folder: row.Folder, TokensToday: *row.TokensToday}
		}
	}
	if len(api) != len(stats.Sessions) {
		t.Fatalf("API lists %d sessions with tokens, stats %d", len(api), len(stats.Sessions))
	}
	var rows conversations.TokenCounts
	for _, session := range stats.Sessions {
		if session != api[string(session.Tool)+":"+session.ID] {
			t.Errorf("stats session %+v, API %+v", session, api[string(session.Tool)+":"+session.ID])
		}
		if session.ID == statsHiddenID {
			t.Error("stats lists the hidden session")
		}
		if session.ID == statsClaudeID && session.Title != "Parser rewrite" {
			t.Errorf("renamed session title = %q, want the chosen name", session.Title)
		}
		rows.Input += session.TokensToday.Input
	}
	if rows.Input <= stats.TokensTodayTotal.Input {
		t.Errorf("rows add up to %d input, total %d: the subagent thread should count in both Codex rows", rows.Input, stats.TokensTodayTotal.Input)
	}
}

func TestConversationsStats_WritesNoMarksOrTabsFile(t *testing.T) {
	t.Parallel()
	h := busyDay(t)
	marks := h.writeMarks(t)
	tabsPath := filepath.Join(filepath.Dir(h.marksPath), "conversation-tabs.json")
	tabs := []byte(`{"version":1,"tabs":{}}` + "\n")
	if err := os.WriteFile(tabsPath, tabs, 0o600); err != nil {
		t.Fatal(err)
	}

	runStats(t, h.scanner(), true)

	for path, want := range map[string][]byte{h.marksPath: marks, tabsPath: tabs} {
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s changed: %q %v", filepath.Base(path), got, err)
		}
	}
	if entries := folderEntries(t, filepath.Dir(h.marksPath)); entries != "conversation-marks.json conversation-tabs.json" {
		t.Errorf("config folder holds %s, want only the two files", entries)
	}

	empty := busyDay(t)
	empty.marksPath = filepath.Join(realDir(t), "agnostic-ai", "conversation-marks.json")
	runStats(t, empty.scanner(), false)
	if _, err := os.Stat(filepath.Dir(empty.marksPath)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a run with no marks file created %s: %v", filepath.Dir(empty.marksPath), err)
	}
}

func folderEntries(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return strings.Join(names, " ")
}

func TestConversationsStats_NamesAStoreItCouldNotRead(t *testing.T) {
	t.Parallel()
	h := busyDay(t)
	h.indexErr = errors.New("database disk image is malformed")

	out, errOut := runStats(t, h.scanner(), true)

	if want := "Codex was not read: Could not read Codex's thread index state_5.sqlite. Its tokens are not in the total.\n"; errOut != want {
		t.Errorf("errors = %q, want %q", errOut, want)
	}
	stats := decodeStats(t, out)
	var codex *conversations.Source
	for i := range stats.Tools {
		if stats.Tools[i].Tool == conversations.ToolCodex {
			codex = &stats.Tools[i]
		}
	}
	if codex == nil || codex.Found || codex.Note == "" {
		t.Errorf("JSON tools = %+v, want Codex not found, with its note", stats.Tools)
	}

	onlyCodex := newStatsHome(t)
	onlyCodex.codexThread(t, statsCodexID, "", "Ship the release", statsCodexTotal("2026-11-07T11:00:00.000Z", 10, 0, 1))
	onlyCodex.indexErr = h.indexErr
	if table, _ := runStats(t, onlyCodex.scanner(), false); table != "No session in the stores read used tokens since 2026-11-07T00:00:00Z.\n" {
		t.Errorf("table with the only store unread = %q", table)
	}
}

func TestConversationsStats_TablePrintsOneLinePerSessionAndATotal(t *testing.T) {
	t.Parallel()
	h := busyDay(t)

	got, _ := runStats(t, h.scanner(), false)

	want := "Tokens since 2026-11-07T00:00:00Z\n" +
		"TOOL   TOKENS  FOLDER            TITLE\n" +
		"codex    9.9K  api               Ship the release\n" +
		"claude   3.7K  shop              Fix the parser\n" +
		"codex     220  api               Check the tests\n" +
		"total   13.6K\n"
	if got != want {
		t.Errorf("table =\n%s\nwant\n%s", got, want)
	}
}

func TestConversationsStats_OrdersEqualCountsById(t *testing.T) {
	t.Parallel()
	h := newStatsHome(t)
	first, second := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	h.claudeSession(t, second, filepath.Join(realDir(t), "b"), "Second", statsClaudeUsage("msg_b", "2026-11-07T09:00:00.000Z", 1, 1, 1, 1))
	h.claudeSession(t, first, filepath.Join(realDir(t), "a"), "First", statsClaudeUsage("msg_a", "2026-11-07T08:00:00.000Z", 1, 1, 1, 1))

	out, _ := runStats(t, h.scanner(), true)

	stats := decodeStats(t, out)
	if len(stats.Sessions) != 2 || stats.Sessions[0].ID != first || stats.Sessions[1].ID != second {
		t.Errorf("sessions = %+v, want %s then %s", stats.Sessions, first, second)
	}
}

func TestConversationsStats_TableFitsEightyCharacters(t *testing.T) {
	t.Parallel()
	h := newStatsHome(t)
	folder := filepath.Join(realDir(t), "a-folder-name-far-longer-than-its-column")
	h.claudeSession(t, statsClaudeID, folder, strings.Repeat("Rewrite the parser for the new grammar ", 4),
		statsClaudeUsage("msg_1", "2026-11-07T09:00:00.000Z", 1, 12_400_000, 0, 1))

	out, _ := runStats(t, h.scanner(), false)

	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if width := len([]rune(line)); width > 80 {
			t.Errorf("line of %d characters: %q", width, line)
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

	out, errOut := runStats(t, h.scanner(), true)
	stats := decodeStats(t, out)
	if stats.TokensSince != "2026-11-07T00:00:00Z" || stats.TokensTodayTotal != (conversations.TokenCounts{}) || stats.Sessions == nil || len(stats.Sessions) != 0 {
		t.Errorf("empty day JSON = %s", out)
	}
	if !strings.Contains(out, `"sessions": []`) {
		t.Errorf("empty day JSON has no empty session list:\n%s", out)
	}
	if errOut != "" {
		t.Errorf("a missing Codex store gives errors: %q", errOut)
	}

	if table, _ := runStats(t, h.scanner(), false); table != "No Claude Code or Codex session used tokens since 2026-11-07T00:00:00Z.\n" {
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

// TestConversationsStats_CommandReadsTheHomeItIsGiven runs the command
// as main does, so the scanner reads the stores from the environment.
// It sets the environment, so it does not run in parallel.
func TestConversationsStats_CommandReadsTheHomeItIsGiven(t *testing.T) {
	root := realDir(t)
	home := filepath.Join(root, "home")
	config := filepath.Join(root, "config")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": config, "APPDATA": config, "LOCALAPPDATA": config,
		"CLAUDE_CONFIG_DIR": filepath.Join(root, "claude"), "CODEX_HOME": filepath.Join(root, "codex"),
		"PATH": filepath.Join(root, "bin"),
	} {
		t.Setenv(key, value)
	}
	folder := filepath.Join(root, "shop")
	writeClaudeSession(t, filepath.Join(root, "claude"), statsClaudeID, folder, "Fix the parser")
	transcript := filepath.Join(root, "claude", "projects", projectFolderName.ReplaceAllString(folder, "-"), statsClaudeID+".jsonl")
	appendJSONLines(t, transcript, statsClaudeUsage("msg_1", time.Now().UTC().Format(time.RFC3339Nano), 2, 1000, 30, 40))
	if err := os.MkdirAll(filepath.Join(root, "codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "codex", "state_5.sqlite"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	cmd := NewRootCmd("test")
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"conversations", "stats", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("conversations stats --json: %v\n%s", err, errOut.String())
	}

	stats := decodeStats(t, out.String())
	if len(stats.Sessions) != 1 || stats.Sessions[0].ID != statsClaudeID || stats.Sessions[0].TokensToday != (conversations.TokenCounts{Input: 2, CacheRead: 1000, CacheWrite: 30, Output: 40}) {
		t.Errorf("sessions = %+v, want the Claude Code session in CLAUDE_CONFIG_DIR", stats.Sessions)
	}
	needs := ""
	for _, source := range stats.Tools {
		if source.Tool == conversations.ToolCodex {
			needs = source.Needs
		}
	}
	if needs != "sqlite3" || !strings.Contains(errOut.String(), "Codex was not read") {
		t.Errorf("Codex needs %q, errors %q: want sqlite3 named on both", needs, errOut.String())
	}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(entry.Name(), "conversation-") {
			t.Errorf("the command wrote %s", path)
		}
		return nil
	})
}

func TestConversationsStats_CommandCountsEveryClaudeConfigFolderTheHomeConfigLists(t *testing.T) {
	root := realDir(t)
	home := filepath.Join(root, "home")
	configHome := filepath.Join(root, "config")
	source := filepath.Join(root, "source")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": configHome, "APPDATA": configHome, "LOCALAPPDATA": configHome,
		"CLAUDE_CONFIG_DIR": filepath.Join(root, "unlisted"), "CODEX_HOME": filepath.Join(root, "codex"),
		"PATH": filepath.Join(root, "bin"), envUserRoot: source,
	} {
		t.Setenv(key, value)
	}
	writeFile(t, filepath.Join(source, config.ConfigFileName), "version: 1\nconversations:\n  claudeConfigDirs: [~/.claude, ~/.claude-personal]\n")
	folder := filepath.Join(root, "shop")
	ids := map[string]string{".claude": statsClaudeID, ".claude-personal": "22222222-2222-4222-8222-222222222222"}
	for dir, id := range ids {
		writeClaudeSession(t, filepath.Join(home, dir), id, folder, "Fix the parser")
		transcript := filepath.Join(home, dir, "projects", projectFolderName.ReplaceAllString(folder, "-"), id+".jsonl")
		appendJSONLines(t, transcript, statsClaudeUsage("msg_"+id[:4], time.Now().UTC().Format(time.RFC3339Nano), 2, 1000, 30, 40))
	}
	writeClaudeSession(t, filepath.Join(root, "unlisted"), "33333333-3333-4333-8333-333333333333", folder, "Not listed")

	var out, errOut bytes.Buffer
	cmd := NewRootCmd("test")
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"conversations", "stats", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("conversations stats --json: %v\n%s", err, errOut.String())
	}

	var counted []string
	for _, session := range decodeStats(t, out.String()).Sessions {
		counted = append(counted, session.ID)
	}
	slices.Sort(counted)
	if want := []string{ids[".claude-personal"], statsClaudeID}; !slices.Equal(counted, want) {
		t.Errorf("sessions = %v, want %v: both listed folders and not CLAUDE_CONFIG_DIR", counted, want)
	}
}
