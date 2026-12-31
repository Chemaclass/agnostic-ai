package antigravity

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func transportEntries() []spec.Entry {
	var entries []spec.Entry
	for _, kind := range []string{"http", "sse", "ws"} {
		entries = append(entries, spec.Entry{
			Kind: spec.KindMCP, Name: kind + "-server",
			Meta: map[string]any{"type": kind, "url": "https://example.com/" + kind},
		})
	}
	return entries
}

func assertOmittedTransports(t *testing.T, notes *emit.Notes, printed *strings.Builder) {
	t.Helper()
	for _, name := range []string{"sse-server", "ws-server"} {
		if !notes.OmittedEntry(target, spec.KindMCP, name) {
			t.Errorf("%s not recorded as left out", name)
		}
	}
	if notes.OmittedEntry(target, spec.KindMCP, "http-server") {
		t.Error("http-server recorded as left out")
	}
	notes.FlushCoverageNotes()
	for _, want := range []string{"2 mcps", "type: http", "Streamable HTTP"} {
		if !strings.Contains(printed.String(), want) {
			t.Errorf("note missing %q: %s", want, printed.String())
		}
	}
}

func TestEmit_MCP_LeavesOutSSEAndWebSocket(t *testing.T) {
	for _, path := range []string{".agents/mcp_config.json", ".agents/plugins/team/mcp_config.json"} {
		dir := testutil.TempCwd(t)
		notes, printed := adaptertest.NewNotes()
		cfg := &config.Config{Outputs: map[string]config.Output{target: {MCPFile: path}}}
		if err := New().Emit(emit.NewSession(notes), spec.NewBundle(transportEntries()), cfg, false); err != nil {
			t.Fatal(err)
		}
		got := adaptertest.ReadFile(t, filepath.Join(dir, path))
		if !strings.Contains(got, `"serverUrl": "https://example.com/http"`) {
			t.Errorf("%s: missing the http server:\n%s", path, got)
		}
		if strings.Contains(got, "sse") || strings.Contains(got, "/ws") {
			t.Errorf("%s: must leave out sse and ws:\n%s", path, got)
		}
		assertOmittedTransports(t, notes, printed)
	}
}

func TestUserMCPServers_LeavesOutSSEAndWebSocket(t *testing.T) {
	notes, printed := adaptertest.NewNotes()
	servers := New().UserMCPServers(transportEntries(), notes)
	if len(servers) != 1 || servers["http-server"] == nil {
		t.Errorf("servers = %v, want only http-server", servers)
	}
	assertOmittedTransports(t, notes, printed)
}

func overriddenTransportEntry() []spec.Entry {
	return []spec.Entry{{
		Kind: spec.KindMCP, Name: "both",
		Meta: map[string]any{"type": "sse", "url": "https://example.com/mcp", "x-antigravity": map[string]any{"type": "http"}},
	}}
}

func TestEmit_MCP_XAntigravityTypeKeepsTheServer(t *testing.T) {
	for _, path := range []string{".agents/mcp_config.json", ".agents/plugins/team/mcp_config.json"} {
		dir := testutil.TempCwd(t)
		notes, printed := adaptertest.NewNotes()
		cfg := &config.Config{Outputs: map[string]config.Output{target: {MCPFile: path}}}
		if err := New().Emit(emit.NewSession(notes), spec.NewBundle(overriddenTransportEntry()), cfg, false); err != nil {
			t.Fatal(err)
		}
		notes.FlushCoverageNotes()
		got := adaptertest.ReadFile(t, filepath.Join(dir, path))
		for _, want := range []string{`"serverUrl": "https://example.com/mcp"`, `"type": "http"`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing %s:\n%s", path, want, got)
			}
		}
		if strings.Contains(printed.String(), "Streamable") {
			t.Errorf("%s: unexpected note: %s", path, printed)
		}
	}
}

func TestUserMCPServers_XAntigravityTypeKeepsTheServer(t *testing.T) {
	servers := New().UserMCPServers(overriddenTransportEntry(), emit.NewNotes(io.Discard))
	server, _ := servers["both"].(map[string]any)
	if server["serverUrl"] != "https://example.com/mcp" || server["type"] != "http" {
		t.Errorf("servers = %v", servers)
	}
}
