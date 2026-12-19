package kiro

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestAgentMCPServers_WritesKiroTimeouts(t *testing.T) {
	collector, notes := adaptertest.NewNotes()

	servers := New().AgentMCPServers([]spec.Entry{{
		Kind: spec.KindMCP, Name: "db",
		Meta: map[string]any{
			"command": "db-mcp",
			"x-kiro":  map[string]any{"timeout": 90000, "requestTimeout": 300000},
		},
	}}, collector)

	got := servers["db"].(map[string]any)
	if got["timeout"] != 90000 || got["requestTimeout"] != 300000 {
		t.Fatalf("server = %v, want timeout 90000 and requestTimeout 300000", got)
	}
	collector.FlushCoverageNotes()
	if notes.Len() != 0 {
		t.Errorf("unexpected note: %s", notes.String())
	}
}

func TestAgentMCPServers_NotesPortableTimeout(t *testing.T) {
	collector, notes := adaptertest.NewNotes()

	servers := New().AgentMCPServers([]spec.Entry{{
		Kind: spec.KindMCP, Name: "db",
		Meta: map[string]any{"command": "db-mcp", "timeout": 45000},
	}}, collector)

	want := map[string]any{"db": map[string]any{"command": "db-mcp"}}
	if !reflect.DeepEqual(servers, want) {
		t.Fatalf("servers = %v, want %v", servers, want)
	}
	collector.FlushCoverageNotes()
	if !strings.Contains(notes.String(), "x-kiro.timeout") || !strings.Contains(notes.String(), "x-kiro.requestTimeout") {
		t.Errorf("note must name both Kiro keys: %s", notes.String())
	}
}

func TestAgentMCPServers_SkipsInvalidKiroTimeout(t *testing.T) {
	collector, notes := adaptertest.NewNotes()

	servers := New().AgentMCPServers([]spec.Entry{{
		Kind: spec.KindMCP, Name: "db",
		Meta: map[string]any{
			"command": "db-mcp",
			"x-kiro":  map[string]any{"timeout": "slow", "requestTimeout": -1},
		},
	}}, collector)

	got := servers["db"].(map[string]any)
	if _, set := got["timeout"]; set {
		t.Errorf("invalid timeout written: %v", got)
	}
	if _, set := got["requestTimeout"]; set {
		t.Errorf("invalid requestTimeout written: %v", got)
	}
	collector.FlushCoverageNotes()
	if !strings.Contains(notes.String(), "x-kiro.timeout") || !strings.Contains(notes.String(), "x-kiro.requestTimeout") {
		t.Errorf("note must name each invalid key: %s", notes.String())
	}
}

func TestProjectMCPServers_WritesRequestTimeoutOnly(t *testing.T) {
	collector, notes := adaptertest.NewNotes()

	servers := projectMCPServers([]spec.Entry{
		{Kind: spec.KindMCP, Name: "db", Meta: map[string]any{
			"command": "db-mcp",
			"x-kiro":  map[string]any{"timeout": 90000, "requestTimeout": 600000},
		}},
		{Kind: spec.KindMCP, Name: "bad", Meta: map[string]any{
			"command": "bad-mcp",
			"x-kiro":  map[string]any{"requestTimeout": 1.5},
		}},
	}, collector)

	db := servers["db"].(map[string]any)
	if db["requestTimeout"] != 600000 {
		t.Errorf("db = %v, want requestTimeout 600000", db)
	}
	if _, set := db["timeout"]; set {
		t.Errorf("timeout must stay agent-only: %v", db)
	}
	if _, set := servers["bad"].(map[string]any)["requestTimeout"]; set {
		t.Errorf("invalid requestTimeout written: %v", servers["bad"])
	}
	collector.FlushCoverageNotes()
	if !strings.Contains(notes.String(), "x-kiro.requestTimeout") || !strings.Contains(notes.String(), ".kiro/settings/mcp.json") {
		t.Errorf("want a note naming the key and file: %s", notes.String())
	}
}
