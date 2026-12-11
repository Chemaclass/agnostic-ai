package pi

import (
	"io"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_MCPProtocolIsWritten(t *testing.T) {
	cases := map[string]map[string]any{
		"top level": {"protocol": "2026-07-28"},
		"x-pi":      {"x-pi": map[string]any{"protocol": "2026-07-28"}},
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			server, _ := emitPiMCPTimeout(t, extra)
			if server["protocol"] != "2026-07-28" {
				t.Errorf("protocol = %v, want 2026-07-28: %v", server["protocol"], server)
			}
		})
	}
}

func TestEmit_MCPProtocolIsLeftOutWhenUnset(t *testing.T) {
	server, _ := emitPiMCPTimeout(t, nil)
	if _, ok := server["protocol"]; ok {
		t.Errorf("protocol written without a source value: %v", server)
	}
}

func TestEmit_MCPProtocolIsWrittenForStdio(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindMCP, Name: "local", Meta: map[string]any{"command": "server", "protocol": "auto"}}
	server, err := mcpServer(entry, emit.NewNotes(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if server["protocol"] != "auto" {
		t.Errorf("protocol = %v, want auto", server["protocol"])
	}
}

func TestEmit_MCPProtocolMustBeAString(t *testing.T) {
	entry := spec.Entry{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"url": "https://example.com/mcp", "protocol": 20260728}}
	_, err := mcpServer(entry, emit.NewNotes(io.Discard))
	if err == nil || !strings.Contains(err.Error(), "protocol must be a string") {
		t.Fatalf("err = %v, want a protocol string error", err)
	}
}
