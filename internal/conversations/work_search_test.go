package conversations

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestScan_WorkSearchFindsEarlierClaudeMessages(t *testing.T) {
	s, stores := testScanner(t, nil, fakeProcesses{})
	file := filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", idSafari+".jsonl")
	write(t, file, lines(
		obj{"type": "user", "cwd": "/tmp/app", "gitBranch": "main", "entrypoint": "cli", "timestamp": "2026-11-07T08:00:00Z", "message": obj{"role": "user", "content": "Start"}},
		obj{"type": "assistant", "message": obj{"role": "assistant", "content": []obj{{"type": "text", "text": "Earlier private text [PR](https://github.com/Example/shop/pull/42/files) on fix/checkout."}}}},
		obj{"type": "user", "message": obj{"role": "user", "content": []obj{{"type": "tool_result", "content": "example/shop#43"}}}},
		obj{"type": "user", "isMeta": true, "message": obj{"role": "user", "content": "example/shop#44"}},
		obj{"type": "user", "message": obj{"role": "user", "content": "example/shop#45 password hunter2"}},
		obj{"type": "last-prompt", "lastPrompt": "Something else"},
		obj{"type": "user", "timestamp": "2026-11-07T08:15:00Z", "message": obj{"role": "user", "content": "Something else"}},
	))
	for _, q := range []string{"example/shop#42", "https://github.com/example/shop/pull/42#discussion_r123", "branch:fix/checkout", "branch:main"} {
		v := s.Scan(t.Context(), ScanOptions{Query: q})
		if len(v.Conversations) != 1 || v.Matches == nil || *v.Matches != 1 {
			t.Errorf("%s: expected one match, got %d", q, len(v.Conversations))
		}
		if strings.Contains(asJSON(t, v), "Earlier private text") {
			t.Error("earlier message leaked")
		}
	}
	for _, q := range []string{"example/shop#4", "example/shop#43", "example/shop#44", "example/shop#45", "another/shop#42", "branch:fix/check", "Earlier private text"} {
		if len(s.Scan(t.Context(), ScanOptions{Query: q}).Conversations) > 0 {
			t.Errorf("%s: unexpected match", q)
		}
	}
}

func TestScan_WorkSearchFindsEarlierCodexReply(t *testing.T) {
	const id = "11111111-0000-4000-8000-000000000001"
	s, stores := testScanner(t, nil, fakeProcesses{})
	write(t, filepath.Join(stores.CodexDir, "state_5.sqlite"), "")
	codexHistory(t, filepath.Join(stores.CodexDir, "thread_history_1.sqlite"), [][5]string{
		{id, "t1", "1", "agentMessage", codexAgentItem("Earlier private text https://github.com/example/shop/pull/42", "")},
		{id, "t1", "2", "commandExecution", codexAgentItem("example/shop#43", "")},
		{id, "t1", "3", "agentMessage", codexAgentItem("example/shop#44 password hunter2", "")},
		{id, "t1", "4", "agentMessage", codexAgentItem("example/shop#45", "password hunter2?")},
		{id, "t1", "5", "agentMessage", codexAgentItem("Done", "Check example/shop#46?")},
		{id, "t1", "6", "agentMessage", codexAgentItem("Review fix/café and fix/it's and fix/a\"b", "")},
		{id, "t2", "7", "userMessage", `{"content":[{"type":"text","text":"Review fix/checkout"}]}`},
		{id, "t3", "8", "userMessage", `{"content":[{"type":"text","text":"Something else"}]}`},
		{id, "t3", "9", "agentMessage", codexAgentItem("Done", "")},
	})
	state := fakeStores(t, map[string]string{"state_5.sqlite|FROM threads": `[{"id":"` + id + `","cwd":"/tmp/app","git_branch":"main","created_at_ms":1762500000000,"updated_at_ms":1762500000000,"originator":"codex-tui","source":"cli","title":"Thread","first_user_message":"Start"}]`})
	s.SQLite = func(ctx context.Context, path, query string) ([]json.RawMessage, error) {
		if filepath.Base(path) == "state_5.sqlite" {
			return state(ctx, path, query)
		}
		return RunSQLite(ctx, path, query)
	}
	for _, q := range []string{"https://github.com/EXAMPLE/shop/pull/42", "example/shop#46", "branch:fix/café", "branch:fix/it's", "branch:fix/a\"b", "branch:fix/checkout"} {
		v := s.Scan(t.Context(), ScanOptions{Query: q})
		if len(v.Conversations) != 1 {
			t.Errorf("%s: expected one match", q)
		}
		if strings.Contains(asJSON(t, v), "Earlier private text") {
			t.Error("earlier message leaked")
		}
	}
	for _, q := range []string{"example/shop#43", "example/shop#44", "example/shop#45", "branch:fix/caf", "branch:fix/it", "branch:fix/Checkout", "Earlier private text"} {
		if len(s.Scan(t.Context(), ScanOptions{Query: q}).Conversations) > 0 {
			t.Errorf("%s: unexpected match", q)
		}
	}
}

func TestScan_WorkSearchKeepsSeparateChatsAndClearsEvidence(t *testing.T) {
	s, stores := testScanner(t, nil, fakeProcesses{})
	for id, text := range map[string]string{
		idSafari: "Review Example/shop#42",
		idCache:  "Recheck https://github.com/example/shop/pull/42/files",
		idSecret: "Review example/shop#420",
		idSide:   "Review other/shop#42",
	} {
		write(t, filepath.Join(stores.ClaudeDir, "projects", "-tmp-app", id+".jsonl"), lines(
			obj{"type": "user", "cwd": "/tmp/app", "entrypoint": "cli", "timestamp": "2026-11-07T08:00:00Z", "message": obj{"role": "user", "content": text}},
		))
	}
	opts := ScanOptions{Query: "example/shop#42"}
	v := s.Scan(t.Context(), opts)
	if len(v.Conversations) != 2 {
		t.Fatalf("got %d chats", len(v.Conversations))
	}
	for _, c := range v.Conversations {
		if (c.ID != idSafari && c.ID != idCache) || c.SearchMatch != "prMention" {
			t.Errorf("unexpected result %s %q", c.ID, c.SearchMatch)
		}
	}
	opts.Tool = ToolCodex
	if len(s.Scan(t.Context(), opts).Conversations) != 0 {
		t.Error("ignored tool filter")
	}
	v = s.Scan(t.Context(), ScanOptions{Query: "shop"})
	if len(v.Conversations) != 4 || strings.Contains(asJSON(t, v), "searchMatch") {
		t.Error("ordinary search retained a work filter")
	}
}

func TestWorkSearchDistinguishesBranchEvidenceWithoutHistory(t *testing.T) {
	s, _ := testScanner(t, nil, fakeProcesses{})
	q, _ := parseWorkSearch("branch:fix/Checkout")
	rows := []Conversation{
		{Tool: ToolCodex, ID: idCache, Branch: "fix/Checkout", Title: "Review fix/Checkout"},
		{Tool: ToolClaude, file: filepath.Join(t.TempDir(), "missing.jsonl"), Prompt: "Review fix/Checkout."},
		{Reply: "See [fix/Checkout](https://github.com/example/shop/tree/fix/Checkout)"},
		{Title: "fix/checkout"},
		{Reply: "fix/Checkout-2"},
		{Reply: "fix/Checkout=v2"},
		{Branch: "fix/Checkout/more"},
	}
	got := s.searchWork(t.Context(), rows, q)
	if len(got) != 3 || got[0].SearchMatch != "branch" || got[1].SearchMatch != "branchMention" || got[2].SearchMatch != "branchMention" {
		t.Errorf("unexpected branch results: %+v", got)
	}
}

func TestWorkSearchBoundsClaudeHistory(t *testing.T) {
	s, stores := testScanner(t, nil, fakeProcesses{})
	path := filepath.Join(stores.ClaudeDir, "history.jsonl")
	write(t, path, lines(obj{"type": "user", "message": obj{"role": "user", "content": "example/shop#42"}}))
	rows := make([]Conversation, historyChatsPerTool+1)
	for i := range rows {
		rows[i] = Conversation{Tool: ToolClaude, file: path}
	}
	q, _ := parseWorkSearch("example/shop#42")
	if got := len(s.searchWork(t.Context(), rows, q)); got != historyChatsPerTool {
		t.Errorf("got %d history matches", got)
	}
}

func TestWorkSearchRejectsTruncatedPrefixes(t *testing.T) {
	for query, text := range map[string]string{"example/shop#42": "example/shop#4200", "branch:fix/cart": "fix/cart-items"} {
		q, _ := parseWorkSearch(query)
		if q.reason(Conversation{Title: truncate(text, len(strings.TrimPrefix(query, "branch:"))+1)}) != "" {
			t.Errorf("%s matched a truncated prefix", query)
		}
	}
}
