package emit

import (
	"encoding/json"
	"io"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestMCPDocument_ServersMap(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"env":     map[string]any{"ROOT": "/tmp"},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	servers, ok := parsed["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("expected mcpServers key: %s", got)
	}
	fs, ok := servers["fs"].(map[string]any)
	if !ok {
		t.Fatalf("expected fs server: %s", got)
	}
	if fs["command"] != "npx" {
		t.Errorf("command mismatch: %v", fs["command"])
	}
	args, _ := fs["args"].([]any)
	if len(args) != 2 {
		t.Errorf("expected 2 args, got %d", len(args))
	}
	if _, ok := fs["type"]; ok {
		t.Errorf("ServersMap schema should not include type field")
	}
}

func TestMCPDocument_VSCodeServers(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y"},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"servers"`) {
		t.Errorf("expected servers key: %s", got)
	}
	if !strings.Contains(got, `"type": "stdio"`) {
		t.Errorf("expected type stdio: %s", got)
	}
}

func TestMCPDocument_HTTPTransport(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{
				"type": "http",
				"url":  "https://example.com/mcp",
				"headers": map[string]any{
					"Authorization": "Bearer x",
				},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "https://example.com/mcp") {
		t.Errorf("missing url: %s", got)
	}
	if !strings.Contains(got, "Bearer x") {
		t.Errorf("missing header: %s", got)
	}
}

func TestMCPDocument_TransportAliases(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		transport string
		meta      map[string]any
		want      []string
		wantType  string
	}{
		{"streamable-http", map[string]any{"url": "https://example.com/mcp"}, []string{`"url": "https://example.com/mcp"`}, `"type": "http"`},
		{"remote", map[string]any{"url": "https://example.com/mcp"}, []string{`"url": "https://example.com/mcp"`}, `"type": "http"`},
		{"local", map[string]any{"command": "npx", "args": []any{"-y", "pkg"}}, []string{`"command": "npx"`, `"-y"`}, ""},
	} {
		meta := map[string]any{"type": tc.transport}
		maps.Copy(meta, tc.meta)
		got, err := DiscardNotes.MCPDocument([]spec.Entry{{Kind: spec.KindMCP, Name: "srv", Meta: meta}}, MCPSchemaServersMap)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing %s in %s", tc.transport, want, got)
			}
		}
		if tc.wantType != "" && !strings.Contains(got, tc.wantType) {
			t.Errorf("%s: missing %s in %s", tc.transport, tc.wantType, got)
		}
		if strings.Contains(got, tc.transport) && tc.transport != "local" {
			t.Errorf("%s: alias leaked into output: %s", tc.transport, got)
		}
	}
}

func TestMCPDocument_ServersMapNoTypeOmitsTransportDiscriminant(t *testing.T) {
	t.Parallel()
	// Warp's remote-server table documents only `url` and `headers`, and a
	// single tab covers "Streamable HTTP or SSE Server (URL)", so there is
	// no transport discriminant to emit (#592). Warp itself moved to its
	// own builder once its entry shape also diverged (#606); this variant
	// stays covered here as reusable infrastructure for the next vendor
	// in the same shape.
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{
				"type":    "sse",
				"url":     "https://example.com/mcp",
				"headers": map[string]any{"Authorization": "Bearer x"},
			},
		},
		{
			Kind: spec.KindMCP,
			Name: "local",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "srv"}},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMapNoType)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, `"type"`) {
		t.Errorf("no-type schema must not emit a transport discriminant:\n%s", got)
	}
	for _, want := range []string{"https://example.com/mcp", "Bearer x", `"command"`, "npx"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
}

func TestMCPDocument_ServersMapKeepsTypeForOtherTargets(t *testing.T) {
	t.Parallel()
	// Guard the default: removing the discriminant for warp must not
	// change what claude, cursor, and the rest emit.
	mcps := []spec.Entry{{
		Kind: spec.KindMCP,
		Name: "remote",
		Meta: map[string]any{"type": "sse", "url": "https://example.com/mcp"},
	}}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"type": "sse"`) {
		t.Errorf("default schema must keep the sse discriminant:\n%s", got)
	}
}

// TestMCPDocument_CwdStaysDroppedForSharedBuilderTargets guards #606:
// warp's `cwd` -> `working_directory` mapping lives entirely in warp's
// own bespoke builder (internal/adapters/warp/mcp.go), not here. Only
// warp's vendor doc was confirmed to name a destination key for `cwd`;
// claude, cursor, copilot, factory, junie, kiro, and qoder all still
// share this builder (MCPSchemaServersMap covers the first six of those,
// MCPSchemaVSCodeServers covers copilot), so a `cwd` in their spec must
// keep silently dropping exactly as before this fix, not gain a guessed
// key of its own.
func TestMCPDocument_CwdStaysDroppedForSharedBuilderTargets(t *testing.T) {
	t.Parallel()
	for _, schema := range []MCPSchema{MCPSchemaServersMap, MCPSchemaVSCodeServers} {
		mcps := []spec.Entry{{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{"command": "npx", "cwd": "./backend"},
		}}
		got, err := DiscardNotes.MCPDocument(mcps, schema)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "working_directory") {
			t.Errorf("schema %d: shared builder must not invent working_directory:\n%s", schema, got)
		}
		if strings.Contains(got, `"cwd"`) {
			t.Errorf("schema %d: shared builder must not pass cwd through verbatim either:\n%s", schema, got)
		}
	}
}

func TestMCPDocument_DescriptionAndDisabled(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "myserver",
			Meta: map[string]any{
				"command":     "npx",
				"description": "My server",
				"disabled":    true,
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	srv := parsed["mcpServers"].(map[string]any)["myserver"].(map[string]any)
	if srv["description"] != "My server" {
		t.Errorf("description not emitted: %v", got)
	}
	if srv["disabled"] != true {
		t.Errorf("disabled not emitted: %v", got)
	}
}

func TestMCPDocument_Roots(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"roots": []any{
					map[string]any{"uri": "file:///workspace", "name": "workspace"},
				},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "file:///workspace") {
		t.Errorf("roots uri not emitted: %s", got)
	}
}

func TestMCPDocument_SSETransport(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "events",
			Meta: map[string]any{
				"type": "sse",
				"url":  "https://example.com/sse",
				"headers": map[string]any{
					"Authorization": "Bearer abc",
				},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "https://example.com/sse") {
		t.Errorf("missing sse url: %s", got)
	}
	if !strings.Contains(got, "Bearer abc") {
		t.Errorf("missing sse header: %s", got)
	}
	// VSCode schema preserves the type discriminator.
	gotVS, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotVS, `"type": "sse"`) {
		t.Errorf("vscode schema should preserve type sse: %s", gotVS)
	}
}

func TestMCPDocument_StdioTypeOnlyWhenVSCodeSchema(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{"command": "npx", "args": []any{"-y"}},
		},
	}
	gotMap, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	// ServersMap schema omits the type discriminator for stdio (default).
	if strings.Contains(gotMap, `"type"`) {
		t.Errorf("servers-map schema should not emit type for stdio default: %s", gotMap)
	}
	gotVS, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotVS, `"type": "stdio"`) {
		t.Errorf("vscode schema must emit type stdio: %s", gotVS)
	}
}

func TestMCPDocument_EmptySkips(t *testing.T) {
	t.Parallel()
	got, err := DiscardNotes.MCPDocument(nil, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Errorf("expected empty string, got %q", got)
	}
}

// StripMCPDisabled backs the claude/cursor/copilot fix for the
// target-audit finding that `disabled: true` is a no-op on those
// targets: none reads a per-server disable key from its project MCP
// file, so writing a dead key would let a user believe the server
// stopped connecting when it did not.
func TestStripMCPDisabled_RemovesKeyAndNotes(t *testing.T) {
	notes, buf := newTestNotes()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx", "disabled": true}},
		{Kind: spec.KindMCP, Name: "db", Meta: map[string]any{"command": "pg", "description": "postgres"}},
	}
	out := notes.StripMCPDisabled("claude", mcps, "no file-based way to pre-disable a project-scoped MCP server")

	got, err := notes.MCPDocument(out, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "disabled") {
		t.Errorf("disabled key must not reach the emitted document: %s", got)
	}
	if !strings.Contains(got, "postgres") {
		t.Errorf("untouched entries must survive unchanged: %s", got)
	}

	notes.FlushCoverageNotes()
	want := "  note: `disabled` on 1 mcp has no effect on claude (no file-based way to pre-disable a project-scoped MCP server)\n"
	if got := buf.String(); got != want {
		t.Errorf("expected field no-op note, got %q", got)
	}
}

// No entry sets `disabled`: no key to strip, no note to buffer, and the
// original entries pass through untouched.
func TestStripMCPDisabled_NoOpWhenNoneDisabled(t *testing.T) {
	notes, buf := newTestNotes()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	out := notes.StripMCPDisabled("cursor", mcps, "reason")
	if len(out) != 1 || out[0].Name != "fs" {
		t.Errorf("expected the single entry to pass through unchanged, got %+v", out)
	}
	notes.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Errorf("expected no note when nothing was disabled, got: %s", buf)
	}
}

// The caller's slice and its Meta maps must not be mutated in place —
// other adapters (or a second call for a different target) may still
// hold a reference to the original bundle.
func TestStripMCPDisabled_DoesNotMutateInput(t *testing.T) {
	notes := NewNotes(io.Discard)
	original := map[string]any{"command": "npx", "disabled": true}
	mcps := []spec.Entry{{Kind: spec.KindMCP, Name: "fs", Meta: original}}
	notes.StripMCPDisabled("claude", mcps, "reason")
	if _, ok := original["disabled"]; !ok {
		t.Errorf("caller's Meta map must not be mutated, disabled key was removed from it")
	}
}

// StripMCPDescription backs the junie fix: no Junie page documents a
// per-server description, so the key is inert in a file the tool parses
// against its own field list (#858).
func TestStripMCPDescription_RemovesKeyAndNotes(t *testing.T) {
	notes, buf := newTestNotes()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx", "description": "local files"}},
		{Kind: spec.KindMCP, Name: "db", Meta: map[string]any{"command": "pg"}},
	}
	out := notes.StripMCPDescription("junie", mcps, "no per-server description key")

	got, err := notes.MCPDocument(out, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "description") || strings.Contains(got, "local files") {
		t.Errorf("description must not reach the emitted document: %s", got)
	}
	if !strings.Contains(got, `"command": "pg"`) {
		t.Errorf("untouched entries must survive unchanged: %s", got)
	}

	notes.FlushCoverageNotes()
	want := "  note: `description` on 1 mcp has no effect on junie (no per-server description key)\n"
	if got := buf.String(); got != want {
		t.Errorf("expected field no-op note, got %q", got)
	}
}

// Same non-mutating contract as StripMCPDisabled: one bundle is shared
// across every target in a sync.
func TestStripMCPDescription_DoesNotMutateInput(t *testing.T) {
	notes := NewNotes(io.Discard)
	original := map[string]any{"command": "npx", "description": "local files"}
	mcps := []spec.Entry{{Kind: spec.KindMCP, Name: "fs", Meta: original}}
	notes.StripMCPDescription("junie", mcps, "reason")
	if _, ok := original["description"]; !ok {
		t.Errorf("caller's Meta map must not be mutated, description key was removed from it")
	}
}

// DropMCPWebSocket keeps the builder's `ws` branch honest: it renders
// Claude Code's documented `{type, url}` shape, so a target whose
// vendor documents no WebSocket transport (augment) or a differently
// shaped one (qoder's `tcp` object) drops the entry with a note instead
// of inheriting a server that cannot connect (#855).
func TestDropMCPWebSocket_DropsEntryAndNotes(t *testing.T) {
	notes, buf := newTestNotes()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "socket", Meta: map[string]any{"type": "ws", "url": "wss://example.test/mcp"}},
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "http", "url": "https://example.test/mcp"}},
	}
	out := notes.DropMCPWebSocket("augment", mcps, "WebSocket transport is not supported")
	if len(out) != 1 || out[0].Name != "remote" {
		t.Fatalf("expected only the http entry to survive, got %+v", out)
	}
	if len(mcps) != 2 {
		t.Errorf("caller's slice must not be mutated, got %+v", mcps)
	}

	notes.FlushCoverageNotes()
	want := "  note: 1 mcp reaches augment only in the source dir (WebSocket transport is not supported)\n"
	if got := buf.String(); got != want {
		t.Errorf("expected coverage gap note, got %q", got)
	}
}

// No ws entry means no drop and no note.
func TestDropMCPWebSocket_NoOpWithoutWebSocketEntries(t *testing.T) {
	notes, buf := newTestNotes()
	mcps := []spec.Entry{{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}}}
	if out := notes.DropMCPWebSocket("qoder", mcps, "reason"); len(out) != 1 {
		t.Errorf("expected the single entry to pass through, got %+v", out)
	}
	notes.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Errorf("expected no note when nothing was dropped, got: %s", buf)
	}
}

// TestMCPDocument_WSTransport guards audit finding B8. Before `ws`
// shared the remote branch, a WebSocket entry matched neither the
// "stdio" nor the "http", "sse" case, so it was written with no
// command, no url, and no type: a malformed server object emitted with
// no warning, on both claude's .mcp.json and cursor's .cursor/mcp.json.
// Claude documents `type: "ws"` as taking the same url/headers fields
// as http, and Qoder documents the same transport.
func TestMCPDocument_WSTransport(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "socket",
			Meta: map[string]any{
				"type": "ws",
				"url":  "wss://example.com/ws",
				"headers": map[string]any{
					"Authorization": "Bearer xyz",
				},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	servers, ok := parsed["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("missing mcpServers: %s", got)
	}
	entry, ok := servers["socket"].(map[string]any)
	if !ok {
		t.Fatalf("missing socket server: %s", got)
	}
	if entry["url"] != "wss://example.com/ws" {
		t.Errorf("url = %v, want the ws url (dropped entirely before B8)", entry["url"])
	}
	if entry["type"] != "ws" {
		t.Errorf("type = %v, want %q so the transport is not ambiguous", entry["type"], "ws")
	}
	if _, ok := entry["headers"]; !ok {
		t.Errorf("headers dropped: %s", got)
	}
}

// cursor.com/docs/mcp.md documents `envFile` (stdio only) and an `auth`
// object (CLIENT_ID / CLIENT_SECRET / scopes, remote servers using
// `url`). Both are cursor-specific, so they must stay off by default
// and only appear when the caller opts in via WithCursorMCPExtras. See
// #661.
func TestMCPDocument_CursorExtrasOffByDefault(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{"command": "npx", "envFile": ".env"},
		},
		{
			Kind: spec.KindMCP,
			Name: "oauth-server",
			Meta: map[string]any{
				"type": "http",
				"url":  "https://example.test/mcp",
				"auth": map[string]any{"CLIENT_ID": "abc", "CLIENT_SECRET": "xyz", "scopes": []any{"read", "write"}},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "envFile") {
		t.Errorf("envFile must not appear without WithCursorMCPExtras: %s", got)
	}
	if strings.Contains(got, "CLIENT_ID") {
		t.Errorf("auth must not appear without WithCursorMCPExtras: %s", got)
	}
}

func TestMCPDocument_CursorExtras_EnvFileStdioOnly(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{"command": "npx", "envFile": "${workspaceFolder}/.env"},
		},
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "envFile": ".env"},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap, WithCursorMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	servers := parsed["mcpServers"].(map[string]any)
	fs := servers["fs"].(map[string]any)
	if fs["envFile"] != "${workspaceFolder}/.env" {
		t.Errorf("stdio envFile missing: %s", got)
	}
	remote := servers["remote"].(map[string]any)
	if _, ok := remote["envFile"]; ok {
		t.Errorf("remote server must not carry envFile (stdio only per vendor doc): %s", got)
	}
}

func TestMCPDocument_CursorExtras_AuthOnRemoteServers(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "oauth-server",
			Meta: map[string]any{
				"type": "http",
				"url":  "https://example.test/mcp",
				"auth": map[string]any{
					"CLIENT_ID":     "your-oauth-client-id",
					"CLIENT_SECRET": "your-client-secret",
					"scopes":        []any{"read", "write"},
				},
			},
		},
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"auth":    map[string]any{"CLIENT_ID": "irrelevant"},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap, WithCursorMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	servers := parsed["mcpServers"].(map[string]any)
	oauth := servers["oauth-server"].(map[string]any)
	auth, ok := oauth["auth"].(map[string]any)
	if !ok {
		t.Fatalf("expected auth object: %s", got)
	}
	if auth["CLIENT_ID"] != "your-oauth-client-id" || auth["CLIENT_SECRET"] != "your-client-secret" {
		t.Errorf("auth CLIENT_ID/CLIENT_SECRET mismatch: %v", auth)
	}
	scopes, _ := auth["scopes"].([]any)
	if len(scopes) != 2 {
		t.Errorf("expected 2 scopes, got %v", auth["scopes"])
	}
	fs := servers["fs"].(map[string]any)
	if _, ok := fs["auth"]; ok {
		t.Errorf("stdio server must not carry auth (remote-only per vendor doc): %s", got)
	}
}

// The shared builder also serves claude, kiro, junie, qoder, factory,
// and copilot's root-mcp-file mirror. None documents envFile or auth,
// so WithCursorMCPExtras must stay opt-in rather than a schema-wide
// default; this test only guards that the option itself has no
// hard-coded schema check that would silently no-op it elsewhere.
func TestMCPDocument_CursorExtras_AppliesRegardlessOfSchema(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{"command": "npx", "envFile": ".env"},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers, WithCursorMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "envFile") {
		t.Errorf("expected envFile: the option itself is schema-independent; callers gate it by only passing it for cursor.go: %s", got)
	}
}

// VS Code's five documented mcp.json fields with no route into the
// shared builder before WithVSCodeMCPExtras (target-audit 2026-09-08,
// #692): code.visualstudio.com/docs/agents/reference/mcp-configuration
// documents cwd, envFile, dev, and sandboxEnabled on stdio servers, and
// oauth on http/sse servers.
func TestMCPDocument_VSCodeExtrasOffByDefault(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command":        "node",
				"cwd":            "${workspaceFolder}",
				"envFile":        "${workspaceFolder}/.env",
				"dev":            map[string]any{"watch": "src/**/*.ts", "debug": map[string]any{"type": "node"}},
				"sandboxEnabled": true,
			},
		},
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{
				"type":  "http",
				"url":   "https://example.test/mcp",
				"oauth": map[string]any{"clientId": "example-client-id"},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers)
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"cwd", "envFile", "dev", "sandboxEnabled", "oauth", "clientId"} {
		if strings.Contains(got, absent) {
			t.Errorf("%q must not appear without WithVSCodeMCPExtras: %s", absent, got)
		}
	}
}

func TestMCPDocument_VSCodeExtras_StdioFields(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "py-server",
			Meta: map[string]any{
				"command": "python",
				"cwd":     "${workspaceFolder}",
				"envFile": "${workspaceFolder}/.env",
				"dev": map[string]any{
					"watch": "**/*.py",
					"debug": map[string]any{"type": "debugpy", "debugpyPath": "/opt/debugpy"},
				},
				"sandboxEnabled": true,
			},
		},
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{
				"type":    "http",
				"url":     "https://example.test/mcp",
				"cwd":     "/should/not/appear",
				"envFile": ".env",
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers, WithVSCodeMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	servers := parsed["servers"].(map[string]any)
	py := servers["py-server"].(map[string]any)
	if py["cwd"] != "${workspaceFolder}" {
		t.Errorf("cwd missing: %s", got)
	}
	if py["envFile"] != "${workspaceFolder}/.env" {
		t.Errorf("envFile missing: %s", got)
	}
	if py["sandboxEnabled"] != true {
		t.Errorf("sandboxEnabled missing: %s", got)
	}
	dev, ok := py["dev"].(map[string]any)
	if !ok {
		t.Fatalf("expected dev object: %s", got)
	}
	if dev["watch"] != "**/*.py" {
		t.Errorf("dev.watch mismatch: %v", dev["watch"])
	}
	debug, ok := dev["debug"].(map[string]any)
	if !ok {
		t.Fatalf("expected dev.debug object: %s", got)
	}
	// A wrong-key mapping (e.g. flattening debug.type onto dev) would
	// still leave "debugpy" somewhere in the JSON blob, so assert the
	// exact nested path rather than a substring match.
	if debug["type"] != "debugpy" || debug["debugpyPath"] != "/opt/debugpy" {
		t.Errorf("dev.debug mismatch: %v", debug)
	}
	remote := servers["remote"].(map[string]any)
	for _, key := range []string{"cwd", "envFile", "dev", "sandboxEnabled"} {
		if _, ok := remote[key]; ok {
			t.Errorf("remote server must not carry stdio-only %q (vendor scopes it to stdio): %s", key, got)
		}
	}
}

func TestMCPDocument_VSCodeExtras_OAuthOnRemoteServers(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "oauth-server",
			Meta: map[string]any{
				"type": "http",
				"url":  "https://example.test/mcp",
				"oauth": map[string]any{
					"clientId":          "example-client-id",
					"enterpriseManaged": true,
				},
			},
		},
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"oauth":   map[string]any{"clientId": "irrelevant"},
			},
		},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers, WithVSCodeMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	servers := parsed["servers"].(map[string]any)
	oauthServer := servers["oauth-server"].(map[string]any)
	oauth, ok := oauthServer["oauth"].(map[string]any)
	if !ok {
		t.Fatalf("expected oauth object: %s", got)
	}
	if oauth["clientId"] != "example-client-id" || oauth["enterpriseManaged"] != true {
		t.Errorf("oauth field mismatch: %v", oauth)
	}
	fs := servers["fs"].(map[string]any)
	if _, ok := fs["oauth"]; ok {
		t.Errorf("stdio server must not carry oauth (http/sse-only per vendor doc): %s", got)
	}
}

// Cursor's own stdio table marks `type` required: "**type** | Yes |
// Server connection type | `"stdio"`" (cursor.com/docs/mcp.md), and
// every JSON example on that page carries it. Claude Code documents the
// opposite ("Claude Code reads an entry with no `type` as a stdio
// server", code.claude.com/docs/en/mcp), so this stays behind the
// cursor option rather than becoming a schema-wide default (#895).
func TestMCPDocument_CursorExtras_StdioCarriesType(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap, WithCursorMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"type": "stdio"`) {
		t.Errorf("expected an explicit stdio type for cursor: %s", got)
	}
}

// Without the cursor option a stdio entry stays type-less, which is
// what Claude Code, Kiro, Junie, Qoder, Factory, and Copilot's root
// mirror all read as stdio already.
func TestMCPDocument_StdioTypeStaysOffByDefault(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, `"type"`) {
		t.Errorf("stdio must stay type-less without the cursor option: %s", got)
	}
}

// VS Code documents a per-server sandbox object on stdio servers with
// filesystem.allowWrite/denyRead/denyWrite and
// network.allowedDomains/deniedDomains (#2212).
func TestMCPDocument_VSCodeExtras_SandboxOnStdioServers(t *testing.T) {
	t.Parallel()
	sandbox := map[string]any{
		"filesystem": map[string]any{
			"allowWrite": []any{"${workspaceFolder}"},
			"denyRead":   []any{"secrets/"},
			"denyWrite":  []any{"dist/"},
			"readOnly":   []any{"unknown"},
		},
		"network": map[string]any{
			"allowedDomains": []any{"api.example.test"},
			"deniedDomains":  []any{"evil.example.test"},
		},
		"process": map[string]any{"allow": []any{"x"}},
	}
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "box", Meta: map[string]any{"command": "node", "sandboxEnabled": true, "sandbox": sandbox}},
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "sandbox": sandbox}},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers, WithVSCodeMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	want := map[string]any{
		"filesystem": map[string]any{
			"allowWrite": []any{"${workspaceFolder}"},
			"denyRead":   []any{"secrets/"},
			"denyWrite":  []any{"dist/"},
		},
		"network": map[string]any{
			"allowedDomains": []any{"api.example.test"},
			"deniedDomains":  []any{"evil.example.test"},
		},
	}
	if box := parsed.Servers["box"]["sandbox"]; !reflect.DeepEqual(box, want) {
		t.Errorf("box sandbox = %#v, want %#v", box, want)
	}
	if _, ok := parsed.Servers["remote"]["sandbox"]; ok {
		t.Errorf("remote server must not carry the stdio-only sandbox: %s", got)
	}

	plain, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "sandbox") {
		t.Errorf("sandbox must not appear without WithVSCodeMCPExtras: %s", plain)
	}
}

func TestMCPDocument_VSCodeExtras_ReadXCopilot(t *testing.T) {
	t.Parallel()
	mcps := []spec.Entry{
		{Kind: spec.KindMCP, Name: "scoped", Meta: map[string]any{
			"command": "node",
			"x-copilot": map[string]any{
				"cwd":            "${workspaceFolder}/app",
				"envFile":        "${workspaceFolder}/.env",
				"sandboxEnabled": true,
				"sandbox":        map[string]any{"filesystem": map[string]any{"allowWrite": []any{"${workspaceFolder}/out"}}},
				"dev":            map[string]any{"watch": "src/**"},
			},
		}},
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{
			"type": "http", "url": "https://example.test/mcp",
			"x-copilot": map[string]any{"oauth": map[string]any{"clientId": "scoped-id"}},
		}},
		{Kind: spec.KindMCP, Name: "wins", Meta: map[string]any{
			"command": "node",
			"cwd":     "top",
			"x-copilot": map[string]any{
				"cwd": "scoped",
			},
		}},
		{Kind: spec.KindMCP, Name: "top", Meta: map[string]any{"command": "node", "cwd": "top", "sandboxEnabled": true}},
	}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers, WithVSCodeMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	scoped := parsed.Servers["scoped"]
	if scoped["cwd"] != "${workspaceFolder}/app" || scoped["envFile"] != "${workspaceFolder}/.env" || scoped["sandboxEnabled"] != true {
		t.Errorf("x-copilot stdio fields missing: %s", got)
	}
	if _, ok := scoped["sandbox"].(map[string]any); !ok {
		t.Errorf("x-copilot sandbox missing: %s", got)
	}
	if dev, ok := scoped["dev"].(map[string]any); !ok || dev["watch"] != "src/**" {
		t.Errorf("x-copilot dev missing: %s", got)
	}
	if oauth, ok := parsed.Servers["remote"]["oauth"].(map[string]any); !ok || oauth["clientId"] != "scoped-id" {
		t.Errorf("x-copilot oauth missing: %s", got)
	}
	if parsed.Servers["wins"]["cwd"] != "scoped" {
		t.Errorf("x-copilot must win over the top level: %s", got)
	}
	if top := parsed.Servers["top"]; top["cwd"] != "top" || top["sandboxEnabled"] != true {
		t.Errorf("top-level fields must still work: %s", got)
	}

	plain, err := DiscardNotes.MCPDocument(mcps, MCPSchemaVSCodeServers)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "scoped-id") || strings.Contains(plain, "sandbox") {
		t.Errorf("x-copilot VS Code fields must not appear without WithVSCodeMCPExtras: %s", plain)
	}
}

func TestMCPDocument_CopilotNativeClientSettings(t *testing.T) {
	for _, transport := range []string{"stdio", "http", "sse"} {
		t.Run(transport, func(t *testing.T) {
			meta := map[string]any{"type": transport, "command": "server", "url": "https://example.invalid/mcp", "x-copilot": map[string]any{"oauthClientId": "client", "cwd": "/tmp", "timeout": 45000, "oauth": map[string]any{"clientId": "editor"}}}
			got, err := DiscardNotes.MCPDocument([]spec.Entry{{Kind: spec.KindMCP, Name: "probe", Meta: meta}}, MCPSchemaServersMap, WithCopilotCLIMCPExtras(nil))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, `"timeout": 45000`) {
				t.Errorf("timeout missing: %s", got)
			}
			if transport == "stdio" {
				if !strings.Contains(got, `"cwd": "/tmp"`) {
					t.Errorf("cwd missing: %s", got)
				}
				if strings.Contains(got, "oauthClientId") {
					t.Errorf("remote auth leaked into stdio: %s", got)
				}
			} else if !strings.Contains(got, `"oauthClientId": "client"`) {
				t.Errorf("client ID missing: %s", got)
			}
			if strings.Contains(got, `"oauth":`) {
				t.Errorf("editor OAuth leaked: %s", got)
			}
		})
	}
}

func TestMCPDocument_CopilotNativeExtraServerFields(t *testing.T) {
	var warnings strings.Builder
	notes := NewNotes(&warnings)
	enums := map[string][]string{
		"deferTools":     {"auto", "never"},
		"filterMapping":  {"none", "markdown", "hidden_characters"},
		"oauthGrantType": {"authorization_code", "client_credentials"},
	}
	extras := map[string]any{
		"oauthClientId": "abc", "oauthScopes": []any{"read"}, "oauthPublicClient": false,
		"oauthGrantType": "client_credentials", "deferTools": "never", "filterMapping": "markdown",
		"slowConnectionThresholdMs": 5000, "disableToolCache": true, "oidc": true,
	}
	build := func(transport string, x map[string]any) map[string]any {
		t.Helper()
		meta := map[string]any{"type": transport, "command": "server", "url": "https://example.invalid/mcp", "x-copilot": x}
		got, err := notes.MCPDocument([]spec.Entry{{Kind: spec.KindMCP, Name: "probe", Meta: meta}}, MCPSchemaServersMap, WithCopilotCLIMCPExtras(enums))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Servers map[string]map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(got), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Servers["probe"]
	}
	has := func(m map[string]any, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				t.Errorf("missing %s: %v", k, m)
			}
		}
	}
	lacks := func(m map[string]any, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if _, ok := m[k]; ok {
				t.Errorf("unexpected %s: %v", k, m)
			}
		}
	}
	for _, transport := range []string{"http", "sse"} {
		got := build(transport, extras)
		has(got, "oauthScopes", "oauthPublicClient", "oauthGrantType", "oidc", "deferTools", "filterMapping", "slowConnectionThresholdMs")
		lacks(got, "disableToolCache")
		if got["oauthPublicClient"] != false {
			t.Errorf("false lost: %v", got)
		}
		for key := range enums {
			if got[key] != extras[key] {
				t.Errorf("%s %s = %v, want %v", transport, key, got[key], extras[key])
			}
		}
	}
	local := build("stdio", extras)
	has(local, "disableToolCache", "deferTools", "filterMapping", "slowConnectionThresholdMs", "oidc")
	lacks(local, "oauthScopes", "oauthPublicClient", "oauthGrantType")
	for _, v := range []any{0, -1, 2147483648, 1.5, "5"} {
		lacks(build("http", map[string]any{"slowConnectionThresholdMs": v}), "slowConnectionThresholdMs")
	}
	if got := build("http", map[string]any{"slowConnectionThresholdMs": 2147483647}); got["slowConnectionThresholdMs"] == nil {
		t.Errorf("max value dropped: %v", got)
	}
	if got := build("http", map[string]any{"slowConnectionThresholdMs": 5000.0}); got["slowConnectionThresholdMs"] == nil {
		t.Errorf("whole float dropped: %v", got)
	}
	lacks(build("http", map[string]any{"oauthScopes": []any{"read", 1}}), "oauthScopes")
	lacks(build("stdio", map[string]any{"oauthGrantType": "password", "filterMapping": map[string]any{"tool": "none"}}), "oauthGrantType", "filterMapping")
	notes.FlushCoverageNotes()
	if warnings.Len() > 0 {
		t.Errorf("unexpected notes for valid, non-text, or inapplicable options: %s", &warnings)
	}
	warnings.Reset()

	bad := build("http", map[string]any{
		"oauthScopes": []any{}, "oauthPublicClient": "no", "oauthGrantType": "password", "deferTools": "sometimes",
		"filterMapping": "other\nnext", "slowConnectionThresholdMs": 0, "oidc": "yes",
	})
	lacks(bad, "oauthScopes", "oauthPublicClient", "oauthGrantType", "deferTools", "filterMapping", "slowConnectionThresholdMs", "oidc")
	notes.FlushCoverageNotes()
	want := []string{
		`copilot: MCP "probe" deferTools "sometimes" must be one of auto, never`,
		`copilot: MCP "probe" filterMapping "other\nnext" must be one of none, markdown, hidden_characters`,
		`copilot: MCP "probe" oauthGrantType "password" must be one of authorization_code, client_credentials`,
	}
	for _, line := range want {
		if !strings.Contains(warnings.String(), line) {
			t.Errorf("missing note %q in %s", line, &warnings)
		}
	}
	if count := strings.Count(warnings.String(), "\n"); count != len(want) {
		t.Errorf("got %d lines, want %d notes: %s", count, len(want), &warnings)
	}
}

func TestMCPDocument_KiroExtras_OAuthResource(t *testing.T) {
	t.Parallel()
	remote := func(name string, resource any) spec.Entry {
		return spec.Entry{Kind: spec.KindMCP, Name: name, Meta: map[string]any{
			"type": "http", "url": "https://example.test/mcp",
			"oauth": map[string]any{"clientId": "abc", "resource": resource},
		}}
	}
	mcps := []spec.Entry{remote("str", "api://app"), remote("off", false), remote("num", 5), remote("on", true)}
	got, err := DiscardNotes.MCPDocument(mcps, MCPSchemaServersMap, WithKiroMCPExtras())
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatal(err)
	}
	servers := parsed["mcpServers"]
	oauth := func(name string) map[string]any { return servers[name]["oauth"].(map[string]any) }
	if oauth("str")["resource"] != "api://app" {
		t.Errorf("string resource lost: %s", got)
	}
	if v, ok := oauth("off")["resource"]; !ok || v != false {
		t.Errorf("resource: false must be written: %s", got)
	}
	for _, name := range []string{"num", "on"} {
		if _, ok := oauth(name)["resource"]; ok {
			t.Errorf("%s: invalid resource written: %s", name, got)
		}
	}
}
