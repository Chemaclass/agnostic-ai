package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/conversations"
)

func appendClaudeUsage(t *testing.T, claudeDir, id, messageID string, output int64) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(claudeDir, "projects", "*", id+".jsonl"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("transcript of %s: %v %v", id, matches, err)
	}
	line, err := json.Marshal(map[string]any{
		"type": "assistant", "timestamp": "2026-11-07T09:00:00.000Z",
		"message": map[string]any{"id": messageID, "model": "claude-opus-5-5", "role": "assistant",
			"content": []map[string]any{{"type": "text", "text": "Done."}},
			"usage":   map[string]any{"input_tokens": 2, "cache_read_input_tokens": 1000, "cache_creation_input_tokens": 30, "output_tokens": output}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(matches[0], os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestConversationsHandler_ListCarriesTokensToday(t *testing.T) {
	handler, _, _ := conversationsFixture(t, true)
	appendClaudeUsage(t, handler.scanner.Stores.ClaudeDir, inProject, "msg_1", 40)
	get, decode := cpuListRequests(t, handler)

	first := get("")
	view := decode(first)
	want := conversations.TokenCounts{Input: 2, CacheRead: 1000, CacheWrite: 30, Output: 40}
	if view.TokensTodayTotal == nil || *view.TokensTodayTotal != want || view.TokensSince != "2026-11-07T00:00:00Z" {
		t.Fatalf("today's total = %+v since %q, want %+v since midnight", view.TokensTodayTotal, view.TokensSince, want)
	}
	for _, row := range view.Conversations {
		if row.ID == inProject && (row.TokensToday == nil || *row.TokensToday != want) {
			t.Errorf("working row tokens = %+v, want %+v", row.TokensToday, want)
		}
		if row.ID != inProject && row.TokensToday != nil {
			t.Errorf("row %s with no usage shows tokens %+v", row.ID, row.TokensToday)
		}
	}

	appendClaudeUsage(t, handler.scanner.Stores.ClaudeDir, inProject, "msg_2", 60)
	next := get(first.Header().Get("ETag"))
	if view := decode(next); view.TokensTodayTotal == nil || view.TokensTodayTotal.Output != 100 || view.TokensTodayTotal.CacheRead != 2000 {
		t.Errorf("total after another turn = %+v, want output 100 and cache reads 2000", view.TokensTodayTotal)
	}
}

func TestConversationsHandler_SearchCarriesNoTokens(t *testing.T) {
	handler, _, _ := conversationsFixture(t, true)
	appendClaudeUsage(t, handler.scanner.Stores.ClaudeDir, inProject, "msg_1", 40)
	request := httptest.NewRequest(http.MethodGet, "/api/views/conversations?q=parser", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	_, decode := cpuListRequests(t, handler)

	view := decode(recorder)
	if view.TokensTodayTotal != nil || view.TokensSince != "" {
		t.Errorf("search total = %+v since %q, want none", view.TokensTodayTotal, view.TokensSince)
	}
	if len(view.Conversations) == 0 {
		t.Fatal("the search found no row")
	}
	for _, row := range view.Conversations {
		if row.TokensToday != nil {
			t.Errorf("search row %s shows tokens %+v", row.ID, row.TokensToday)
		}
	}
}
