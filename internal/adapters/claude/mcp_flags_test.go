package claude

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_MCP_PreservesBooleanFlags(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "loaded", Meta: map[string]any{"command": "example-server", "alwaysLoad": true, "bareElicitationCapability": false}},
		{Kind: spec.KindMCP, Name: "deferred", Meta: map[string]any{"type": "http", "url": "https://example.invalid/mcp", "alwaysLoad": false, "bareElicitationCapability": true}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]bool{
		"loaded":   {"alwaysLoad": true, "bareElicitationCapability": false},
		"deferred": {"alwaysLoad": false, "bareElicitationCapability": true},
	}
	for name, fields := range want {
		for key, value := range fields {
			got, ok := doc.Servers[name][key].(bool)
			if !ok || got != value {
				t.Errorf("%s.%s = %#v, want %v", name, key, doc.Servers[name][key], value)
			}
		}
	}
}

func TestEmit_MCP_WritesDiscoveryCacheAndNotesNonBoolean(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	var out strings.Builder
	notes := emit.NewNotes(&out)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "off", Meta: map[string]any{"command": "srv", "x-claude": map[string]any{"discoveryCache": false}}},
		{Kind: spec.KindMCP, Name: "on", Meta: map[string]any{"type": "http", "url": "https://example.invalid/mcp", "discoveryCache": true}},
		{Kind: spec.KindMCP, Name: "bad", Meta: map[string]any{"command": "srv", "x-claude": map[string]any{"discoveryCache": "no"}}},
		{Kind: spec.KindMCP, Name: "worse", Meta: map[string]any{"command": "srv", "x-claude": map[string]any{"discoveryCache": 1}}},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	data, err := os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if v, ok := doc.Servers["off"]["discoveryCache"].(bool); !ok || v {
		t.Errorf("off.discoveryCache = %#v, want false", doc.Servers["off"]["discoveryCache"])
	}
	if v, ok := doc.Servers["on"]["discoveryCache"].(bool); !ok || !v {
		t.Errorf("on.discoveryCache = %#v, want true", doc.Servers["on"]["discoveryCache"])
	}
	if _, ok := doc.Servers["bad"]["discoveryCache"]; ok {
		t.Errorf("bad server kept a non-boolean discoveryCache")
	}
	if !strings.Contains(out.String(), "on 2 mcp") {
		t.Errorf("want a note naming discoveryCache, got %q", out.String())
	}
}
