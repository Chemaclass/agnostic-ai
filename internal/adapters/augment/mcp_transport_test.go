package augment

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// docs.augmentcode.com/cli/integrations closes the transport set at
// "-t, --transport <transport> - stdio|sse|http (default: "stdio")",
// and no Augment page names a WebSocket transport. The shared builder
// writes `{"type": "ws", "url": ...}` on Claude Code's authority, so a
// ws spec used to produce an Augment entry that looks configured and
// cannot connect (#855).
func TestEmit_MCP_DropsWebSocketTransport(t *testing.T) {
	dir := testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "socket", Meta: map[string]any{"type": "ws", "url": "wss://example.test/mcp"}},
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "http", "url": "https://example.test/mcp"}},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".augment/settings.json"))
	if strings.Contains(got, "socket") || strings.Contains(got, "wss://") {
		t.Errorf("ws entry must not reach .augment/settings.json:\n%s", got)
	}
	if !strings.Contains(got, "https://example.test/mcp") {
		t.Errorf("documented transports must still emit:\n%s", got)
	}

	notes.FlushCoverageNotes()
	if !strings.Contains(buf.String(), "WebSocket transport is not supported") {
		t.Errorf("expected a coverage note naming the dropped transport, got: %s", buf.String())
	}
}

// A ws-only bundle writes no settings file at all, rather than one
// holding an empty `mcpServers` map.
func TestEmit_MCP_WebSocketOnlyWritesNoSettingsFile(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "socket", Meta: map[string]any{"type": "ws", "url": "wss://example.test/mcp"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".augment/settings.json")); !os.IsNotExist(err) {
		t.Errorf("expected no settings file for a ws-only bundle, err=%v", err)
	}
}
