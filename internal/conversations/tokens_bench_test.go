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
// benchTokenSessions sessions written today, each with its subagents.
// It returns the scanner, the session to append to, and the bytes of
// today's files.
func benchTokenStore(b *testing.B) (*Scanner, string, int64) {
	b.Helper()
	scanner, _ := benchClaudeStoreApart(b, 24*time.Hour)
	now := scanner.Now()
	project := filepath.Join(scanner.Stores.ClaudeDir, "projects", "-tmp-app")
	var first string
	for i := range benchTokenSessions {
		id := fmt.Sprintf("%08x-2222-4222-8222-222222222222", i)
		path := filepath.Join(project, id+".jsonl")
		prompt := map[string]any{"type": "user", "cwd": "/tmp/app", "entrypoint": "cli", "timestamp": now.Add(-3 * time.Hour).Format(time.RFC3339), "message": map[string]any{"role": "user", "content": benchPrompt}}
		writeBenchTranscript(b, path, prompt, benchTokenSessionBytes, now.Add(-time.Hour))
		for agent := range benchTokenSubagents {
			writeBenchTranscript(b, filepath.Join(project, id, "subagents", fmt.Sprintf("agent-a%d.jsonl", agent)), nil, benchTokenAgentBytes, now.Add(-time.Hour))
		}
		if first == "" {
			first = path
		}
	}
	var size int64
	for _, source := range scanner.Scan(context.Background(), ScanOptions{}).tokenSources {
		for _, path := range source.files(startOfDay(now)) {
			if info, err := os.Stat(path); err == nil {
				size += info.Size()
			}
		}
	}
	return scanner, first, size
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

// BenchmarkTokensToday times a refresh of the first page while one
// session is written to. status-quo scans with no token figures;
// proposed adds FillTokens with its read positions warm; direct adds a
// full read of today's files on each refresh; cold is the first
// FillTokens of a new server, per byte of today's files.
func BenchmarkTokensToday(b *testing.B) {
	refresh := func(b *testing.B, fill func(*Scanner, *View)) {
		b.Helper()
		scanner, changed, _ := benchTokenStore(b)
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
	b.Run("status-quo", func(b *testing.B) {
		refresh(b, func(*Scanner, *View) {})
	})
	b.Run("proposed", func(b *testing.B) {
		refresh(b, func(s *Scanner, view *View) { s.FillTokens(view) })
	})
	b.Run("direct", func(b *testing.B) {
		refresh(b, func(s *Scanner, view *View) {
			s.tokens = tokenCache{}
			s.FillTokens(view)
		})
	})
	b.Run("cold", func(b *testing.B) {
		scanner, _, size := benchTokenStore(b)
		view := scanner.Scan(context.Background(), ScanOptions{})
		b.SetBytes(size)
		for b.Loop() {
			scanner.tokens = tokenCache{}
			scanner.FillTokens(&view)
		}
	})
}
