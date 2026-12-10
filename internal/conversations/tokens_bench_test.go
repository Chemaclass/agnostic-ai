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

// BenchmarkTokensToday times a refresh of the first page while one
// session is written to, with the first session's quiet subagent files
// written yesterday (old) or an hour ago (idle). status-quo scans with no
// token figures; proposed adds FillTokens between full subagent
// listings; walk adds FillTokens with a full listing, as once a minute;
// direct adds a full read of today's files; cold is the first
// FillTokens of a new server, per byte of today's files.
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
