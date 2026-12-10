package conversations

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	benchTokenSessions     = 4
	benchTokenSessionBytes = 20 << 20
	benchTokenSubagents    = 10
	benchTokenAgentBytes   = 2 << 20
	// benchTokenQuietAgents are a long session's subagent files that
	// stopped writing, all listed on each full listing.
	benchTokenQuietAgents = 600
)

var benchToolResult = strings.Repeat("ok 1 internal/conversations 0.42s\n", 300)

// writeBenchTranscript writes about size bytes of lines shaped like a
// Claude Code transcript: a model call with its usage, then the tool
// result the person's side sends back, which carries no usage.
func writeBenchTranscript(b *testing.B, path string, first map[string]any, size int, at time.Time) {
	b.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		b.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	w := bufio.NewWriter(f)
	encode := func(line any) int {
		data, _ := json.Marshal(line)
		_, _ = w.Write(append(data, '\n'))
		return len(data) + 1
	}
	written := 0
	if first != nil {
		written += encode(first)
	}
	stamp := at.UTC().Format(time.RFC3339Nano)
	for call := 0; written < size; call++ {
		written += encode(benchUsageLine(fmt.Sprintf("msg_%s_%d", filepath.Base(path), call), stamp))
		written += encode(map[string]any{"type": "user", "timestamp": stamp, "message": map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "content": benchToolResult}}}})
	}
	if err := w.Flush(); err != nil {
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

func benchUsageLine(id, stamp string) map[string]any {
	return map[string]any{"type": "assistant", "timestamp": stamp, "message": map[string]any{
		"id": id, "model": "claude-opus-5-5", "role": "assistant",
		"content": []map[string]any{{"type": "text", "text": benchReply}},
		"usage": map[string]any{"input_tokens": 3, "cache_read_input_tokens": 120000, "cache_creation_input_tokens": 900, "output_tokens": 240,
			"cache_creation": map[string]any{"ephemeral_5m_input_tokens": 0, "ephemeral_1h_input_tokens": 900}, "service_tier": "standard"},
	}}
}

// benchTokenStore is benchClaudeStore with sessions a day apart, plus
// benchTokenSessions sessions written today, each with subagent files
// written in the last minute. The first session also holds
// benchTokenQuietAgents files last written idle before now. It returns
// the scanner, the session to append to, and the bytes of today's files.
func benchTokenStore(b *testing.B, idle time.Duration) (*Scanner, string, int64) {
	b.Helper()
	scanner, _ := benchClaudeStoreApart(b, 24*time.Hour)
	now := scanner.Now()
	project := filepath.Join(scanner.Stores.ClaudeDir, "projects", "-tmp-app")
	recent := now.Add(-30 * time.Second)
	var first string
	for i := range benchTokenSessions {
		id := fmt.Sprintf("%08x-2222-4222-8222-222222222222", i)
		path := filepath.Join(project, id+".jsonl")
		prompt := map[string]any{"type": "user", "cwd": "/tmp/app", "entrypoint": "cli", "timestamp": now.Add(-3 * time.Hour).Format(time.RFC3339), "message": map[string]any{"role": "user", "content": benchPrompt}}
		writeBenchTranscript(b, path, prompt, benchTokenSessionBytes, now.Add(-time.Hour))
		subagents := filepath.Join(project, id, "subagents")
		for agent := range benchTokenSubagents {
			agentPath := filepath.Join(subagents, fmt.Sprintf("agent-a%d.jsonl", agent))
			writeBenchTranscript(b, agentPath, nil, benchTokenAgentBytes, now.Add(-time.Hour))
			benchModTime(b, agentPath, recent)
		}
		if first == "" {
			first = path
			for agent := range benchTokenQuietAgents {
				quiet := filepath.Join(subagents, fmt.Sprintf("agent-q%d.jsonl", agent))
				writeBenchTranscript(b, quiet, nil, 1, now.Add(-idle))
				benchModTime(b, quiet, now.Add(-idle))
			}
		}
		benchModTime(b, subagents, recent)
	}
	var size int64
	listing := tokenCache{midnight: startOfDay(now), listings: map[string]*subagentListing{}}
	for _, source := range scanner.Scan(context.Background(), ScanOptions{}).tokenSources {
		hot, quiet := listing.sourceFiles(source, now, map[string]bool{})
		for _, path := range append(hot, quiet...) {
			if info, err := os.Stat(path); err == nil {
				size += info.Size()
			}
		}
	}
	return scanner, first, size
}

func benchModTime(b *testing.B, path string, at time.Time) {
	b.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		b.Fatal(err)
	}
}

func appendBenchCall(b *testing.B, path string, i int, at time.Time) {
	b.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		b.Fatal(err)
	}
	data, _ := json.Marshal(benchUsageLine(fmt.Sprintf("msg_appended_%d", i), at.UTC().Format(time.RFC3339Nano)))
	if _, err := f.Write(append(data, '\n')); err != nil {
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

const (
	benchCodexParentBytes = 20 << 20
	benchCodexParentID    = "c0dec0de-0000-4000-8000-000000000000"
)

// benchCodexShape is a Codex thread's subagent threads: today are
// written in the last minute, old were last written yesterday. In a
// chain each thread spawns the next; otherwise every second thread
// spawns the one after it, two levels deep. first adds a subagent
// thread before them whose index entry has that source.
type benchCodexShape struct {
	today, old int
	bytes      int
	chain      bool
	first      string
}

// benchCodexTokenStore is benchClaudeStoreApart's quiet Claude Code
// sessions plus a Codex thread written today with the subagent threads
// shape asks for. It returns the scanner and the subagent rollout a
// refresh appends to.
func benchCodexTokenStore(b *testing.B, shape benchCodexShape) (*Scanner, string) {
	b.Helper()
	scanner, _ := benchClaudeStoreApart(b, 24*time.Hour)
	now := scanner.Now()
	dir := filepath.Join(scanner.Stores.CodexDir, "sessions", "2026", "11", "07")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scanner.Stores.CodexDir, "state_5.sqlite"), nil, 0o644); err != nil {
		b.Fatal(err)
	}
	recent, yesterday := now.Add(-30*time.Second), now.Add(-24*time.Hour)
	rollout := func(id string, size int, written time.Time) string {
		path := filepath.Join(dir, "rollout-"+id+".jsonl")
		writeBenchRollout(b, path, size, written.Add(-time.Hour))
		benchModTime(b, path, written)
		return path
	}
	parent, _ := json.Marshal(map[string]any{
		"id": benchCodexParentID, "cwd": "/tmp/app", "originator": "codex-tui", "source": "cli", "name": "Parser fix",
		"created_at_ms": now.Add(-3 * time.Hour).UnixMilli(), "updated_at_ms": recent.UnixMilli(),
		"rollout_path": rollout(benchCodexParentID, benchCodexParentBytes, recent),
	})
	var workers []json.RawMessage
	if shape.first != "" {
		row, _ := json.Marshal(map[string]any{"id": "c0dec0de-ffff-4000-8000-000000000000", "source": shape.first, "updated_at_ms": yesterday.UnixMilli()})
		workers = append(workers, row)
	}
	var changed string
	for agent := range shape.today + shape.old {
		id := fmt.Sprintf("c0dec0de-%04x-4000-8000-000000000000", agent+1)
		parentID := benchCodexParentID
		if shape.chain && agent > 0 || !shape.chain && agent%2 == 1 {
			parentID = fmt.Sprintf("c0dec0de-%04x-4000-8000-000000000000", agent)
		}
		written := recent
		if agent >= shape.today {
			written = yesterday
		}
		path := rollout(id, shape.bytes, written)
		if agent < shape.today {
			changed = path
		}
		source, _ := json.Marshal(map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"parent_thread_id": parentID}}})
		row, _ := json.Marshal(map[string]any{"id": id, "source": string(source), "rollout_path": path, "updated_at_ms": written.UnixMilli()})
		workers = append(workers, row)
	}
	scanner.SQLite = func(_ context.Context, path, query string) ([]json.RawMessage, error) {
		switch {
		case filepath.Base(path) != "state_5.sqlite":
		case strings.Contains(query, "thread_source = 'subagent'"):
			return workers, nil
		case strings.Contains(query, "thread_source = 'user'"):
			return []json.RawMessage{parent}, nil
		}
		return nil, errNoSQLite
	}
	return scanner, changed
}

// writeBenchRollout writes about size bytes of lines shaped like a Codex
// rollout: a reply, then the thread's running total.
func writeBenchRollout(b *testing.B, path string, size int, at time.Time) {
	b.Helper()
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	w := bufio.NewWriter(f)
	stamp := at.UTC().Format(time.RFC3339Nano)
	written := 0
	for call := int64(1); written < size; call++ {
		for _, line := range []any{
			map[string]any{"timestamp": stamp, "type": "response_item", "payload": map[string]any{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": benchToolResult}}}},
			benchCodexTotal(stamp, call),
		} {
			data, _ := json.Marshal(line)
			_, _ = w.Write(append(data, '\n'))
			written += len(data) + 1
		}
	}
	if err := w.Flush(); err != nil {
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

func benchCodexTotal(stamp string, call int64) map[string]any {
	usage := map[string]any{"input_tokens": call * 120000, "cached_input_tokens": call * 110000, "output_tokens": call * 240, "reasoning_output_tokens": 0, "total_tokens": call * 120240}
	return map[string]any{"timestamp": stamp, "type": "event_msg", "payload": map[string]any{"type": "token_count", "info": map[string]any{"total_token_usage": usage, "last_token_usage": usage}}}
}

func appendBenchCodexTotal(b *testing.B, path string, i int) {
	b.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		b.Fatal(err)
	}
	data, _ := json.Marshal(benchCodexTotal(time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC).Format(time.RFC3339Nano), int64(1_000_000+i)))
	if _, err := f.Write(append(data, '\n')); err != nil {
		b.Fatal(err)
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
}

// BenchmarkTokensToday times a refresh of the first page while one
// session is written to, with the first session's quiet subagent files
// written yesterday (old) or an hour ago (idle). status-quo scans with no
// token figures; proposed adds FillTokens between full subagent
// listings; walk adds FillTokens with a full listing, as once a minute;
// direct adds a full read of today's files; cold is the first
// FillTokens of a new server, per byte of today's files. The codex
// fixtures refresh a Codex thread with subagent threads below it while
// one of them is written to: scan with no token figures, status-quo
// counting the thread's own rollout, proposed adding the threads below,
// and direct with nothing kept. Their reread subjects read the Codex
// thread index again on each refresh, as after it changed, so they
// also time finding the threads below.
func BenchmarkTokensToday(b *testing.B) {
	refresh := func(b *testing.B, idle time.Duration, fill func(*Scanner, *View)) {
		b.Helper()
		scanner, changed, _ := benchTokenStore(b, idle)
		at := scanner.Now().Add(-time.Minute)
		view := scanner.Scan(context.Background(), ScanOptions{})
		fill(scanner, &view)
		for i := 0; b.Loop(); i++ {
			b.StopTimer()
			appendBenchCall(b, changed, i, at)
			b.StartTimer()
			view := scanner.Scan(context.Background(), ScanOptions{})
			fill(scanner, &view)
		}
	}
	for _, fixture := range []struct {
		name string
		idle time.Duration
	}{{"old", 24 * time.Hour}, {"idle", time.Hour}} {
		b.Run(fixture.name+"/status-quo", func(b *testing.B) {
			refresh(b, fixture.idle, func(*Scanner, *View) {})
		})
		b.Run(fixture.name+"/proposed", func(b *testing.B) {
			refresh(b, fixture.idle, func(s *Scanner, view *View) { s.FillTokens(view) })
		})
		b.Run(fixture.name+"/walk", func(b *testing.B) {
			refresh(b, fixture.idle, func(s *Scanner, view *View) {
				clear(s.tokens.listings)
				s.FillTokens(view)
			})
		})
		b.Run(fixture.name+"/direct", func(b *testing.B) {
			refresh(b, fixture.idle, func(s *Scanner, view *View) {
				s.tokens = tokenCache{}
				s.FillTokens(view)
			})
		})
	}
	codex := func(b *testing.B, shape benchCodexShape, reread bool, fill func(*Scanner, *View)) {
		b.Helper()
		scanner, changed := benchCodexTokenStore(b, shape)
		view := scanner.Scan(context.Background(), ScanOptions{})
		fill(scanner, &view)
		for i := 0; b.Loop(); i++ {
			b.StopTimer()
			appendBenchCodexTotal(b, changed, i)
			b.StartTimer()
			if reread {
				scanner.keptSources = nil
			}
			view := scanner.Scan(context.Background(), ScanOptions{})
			fill(scanner, &view)
		}
	}
	statusQuo := func(s *Scanner, view *View) {
		for ref, source := range view.tokenSources {
			source.below = nil
			view.tokenSources[ref] = source
		}
		s.FillTokens(view)
	}
	proposed := func(s *Scanner, view *View) { s.FillTokens(view) }
	direct := func(s *Scanner, view *View) {
		s.tokens = tokenCache{}
		s.FillTokens(view)
	}
	for _, fixture := range []struct {
		name  string
		shape benchCodexShape
	}{
		{"codex", benchCodexShape{today: 50, old: 10, bytes: 1 << 20}},
		{"codex-chain", benchCodexShape{today: 700, bytes: 4 << 10, chain: true}},
		{"codex-unlinked", benchCodexShape{today: 700, bytes: 4 << 10, first: `{"subagent":`}},
		{"codex-review", benchCodexShape{today: 700, bytes: 4 << 10, first: `{"subagent":"review"}`}},
	} {
		for _, subject := range []struct {
			name string
			fill func(*Scanner, *View)
		}{{"scan", func(*Scanner, *View) {}}, {"status-quo", statusQuo}, {"proposed", proposed}, {"direct", direct}} {
			b.Run(fixture.name+"/"+subject.name, func(b *testing.B) {
				codex(b, fixture.shape, false, subject.fill)
			})
			if subject.name != "direct" {
				b.Run(fixture.name+"/reread/"+subject.name, func(b *testing.B) {
					codex(b, fixture.shape, true, subject.fill)
				})
			}
		}
	}
	b.Run("cold", func(b *testing.B) {
		scanner, _, size := benchTokenStore(b, 24*time.Hour)
		view := scanner.Scan(context.Background(), ScanOptions{})
		b.SetBytes(size)
		for b.Loop() {
			scanner.tokens = tokenCache{}
			scanner.FillTokens(&view)
		}
	})
}
