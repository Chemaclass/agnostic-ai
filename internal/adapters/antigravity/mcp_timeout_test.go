package antigravity

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func emitMCPTimeoutMeta(t *testing.T, extra map[string]any) (server map[string]any, notes string) {
	t.Helper()
	dir := testutil.TempCwd(t)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	meta := map[string]any{"type": "http", "url": "https://api.example.com/mcp/"}
	maps.Copy(meta, extra)
	entries := []spec.Entry{{Kind: spec.KindMCP, Name: "slow", Meta: meta}}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()
	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, ".agents/mcp_config.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.MCPServers["slow"], buf.String()
}

func TestEmit_MCP_TimeoutIsWrittenAsTimeoutSeconds(t *testing.T) {
	cases := []struct {
		ms       any
		seconds  float64
		rounding bool
	}{
		{600000, 600, false},
		{3000, 3, false},
		{1500, 2, true},
		{float64(30000), 30, false},
	}
	for _, c := range cases {
		server, notes := emitMCPTimeoutMeta(t, map[string]any{"timeout": c.ms})
		if got, _ := server["timeoutSeconds"].(float64); got != c.seconds {
			t.Errorf("timeout %v ms: timeoutSeconds = %v, want %v", c.ms, server["timeoutSeconds"], c.seconds)
		}
		if _, set := server["timeout"]; set {
			t.Errorf("timeout %v ms: want no timeout key, got %v", c.ms, server["timeout"])
		}
		if noted := strings.Contains(notes, "antigravity: MCP slow timeout"); noted != c.rounding {
			t.Errorf("timeout %v ms: rounding note = %v, want %v:\n%s", c.ms, noted, c.rounding, notes)
		}
	}
}

func TestEmit_MCP_NoTimeoutSecondsWithoutAPositiveValue(t *testing.T) {
	for _, ms := range []any{nil, 0, -5} {
		extra := map[string]any{}
		if ms != nil {
			extra["timeout"] = ms
		}
		server, notes := emitMCPTimeoutMeta(t, extra)
		if _, set := server["timeoutSeconds"]; set {
			t.Errorf("timeout %v: want no timeoutSeconds, got %v", ms, server["timeoutSeconds"])
		}
		if strings.Contains(notes, "timeout") {
			t.Errorf("timeout %v: want no note:\n%s", ms, notes)
		}
	}
}

func TestEmit_MCP_XAntigravityTimeoutSecondsWins(t *testing.T) {
	for _, native := range []any{45, -1} {
		server, notes := emitMCPTimeoutMeta(t, map[string]any{
			"timeout": 600000, "x-antigravity": map[string]any{"timeoutSeconds": native},
		})
		want, _ := emit.WholeNumber(native)
		if got, _ := server["timeoutSeconds"].(float64); got != float64(want) {
			t.Errorf("timeoutSeconds = %v, want %d", server["timeoutSeconds"], want)
		}
		if strings.Contains(notes, "timeout") {
			t.Errorf("want no note:\n%s", notes)
		}
	}
}

func TestEmit_MCP_XAntigravityTimeoutIsReadAsSecondsAndNeverWritten(t *testing.T) {
	server, notes := emitMCPTimeoutMeta(t, map[string]any{
		"timeout": 600000, "x-antigravity": map[string]any{"timeout": 30},
	})
	if got, _ := server["timeoutSeconds"].(float64); got != 30 {
		t.Errorf("timeoutSeconds = %v, want 30", server["timeoutSeconds"])
	}
	if _, set := server["timeout"]; set {
		t.Errorf("want no timeout key, got %v", server["timeout"])
	}
	if strings.Contains(notes, "timeout") {
		t.Errorf("want no note:\n%s", notes)
	}
}
