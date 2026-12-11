package junie

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func emitJunieMCPs(t *testing.T, entries ...spec.Entry) (servers map[string]map[string]any, notes string, err error) {
	t.Helper()
	testutil.TempCwd(t)
	collector, buf := adaptertest.NewNotes()
	err = New().Emit(emit.NewSession(collector), spec.NewBundle(entries), &config.Config{}, false)
	if err != nil {
		return nil, "", err
	}
	collector.FlushCoverageNotes()
	var got struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, ".junie/mcp/mcp.json")), &got); err != nil {
		t.Fatal(err)
	}
	return got.Servers, buf.String(), nil
}

func remoteOAuth(meta map[string]any) spec.Entry {
	base := map[string]any{"type": "http", "url": "https://example.test/mcp"}
	maps.Copy(base, meta)
	return spec.Entry{Kind: spec.KindMCP, Name: "remote", Meta: base}
}

func TestEmit_MCPRemoteWritesOAuth(t *testing.T) {
	cases := map[string]map[string]any{
		"portable": {"oauth": map[string]any{"clientId": "abc", "callbackPort": 8080}},
		"x-junie":  {"oauth": map[string]any{"clientId": "other"}, "x-junie": map[string]any{"oauth": map[string]any{"clientId": "abc", "callbackPort": 8080}}},
	}
	for name, meta := range cases {
		t.Run(name, func(t *testing.T) {
			servers, _, err := emitJunieMCPs(t, remoteOAuth(meta))
			if err != nil {
				t.Fatal(err)
			}
			oauth, _ := servers["remote"]["oauth"].(map[string]any)
			if oauth["clientId"] != "abc" || oauth["callbackPort"] != float64(8080) || len(oauth) != 2 {
				t.Errorf("oauth = %#v, want clientId abc and callbackPort 8080", servers["remote"]["oauth"])
			}
		})
	}
}

func TestEmit_MCPOAuthCopiesOnlyDocumentedKeys(t *testing.T) {
	servers, _, err := emitJunieMCPs(t, remoteOAuth(map[string]any{"oauth": map[string]any{"clientId": "abc", "scopes": "read", "authServerMetadataUrl": "https://example.test/meta"}}))
	if err != nil {
		t.Fatal(err)
	}
	oauth, _ := servers["remote"]["oauth"].(map[string]any)
	if len(oauth) != 1 || oauth["clientId"] != "abc" {
		t.Errorf("oauth = %#v, want only clientId", oauth)
	}
}

func TestEmit_MCPOAuthLeftOutWhenUnset(t *testing.T) {
	servers, _, err := emitJunieMCPs(t, remoteOAuth(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, set := servers["remote"]["oauth"]; set {
		t.Errorf("oauth written without a source value: %#v", servers["remote"])
	}
}

func TestEmit_MCPOAuthCallbackPortMustBeInRange(t *testing.T) {
	for _, port := range []any{0, -1, 65536, "8080", 1.5} {
		_, _, err := emitJunieMCPs(t, remoteOAuth(map[string]any{"oauth": map[string]any{"callbackPort": port}}))
		if err == nil || !strings.Contains(err.Error(), "callbackPort") || !strings.Contains(err.Error(), "1 to 65535") {
			t.Errorf("port %v: err = %v, want a callbackPort range error", port, err)
		}
	}
	for _, port := range []any{1, 65535} {
		if _, _, err := emitJunieMCPs(t, remoteOAuth(map[string]any{"oauth": map[string]any{"callbackPort": port}})); err != nil {
			t.Errorf("port %v: %v", port, err)
		}
	}
}

func TestEmit_MCPStdioOAuthGetsANote(t *testing.T) {
	servers, notes, err := emitJunieMCPs(t, spec.Entry{Kind: spec.KindMCP, Name: "local", Meta: map[string]any{"command": "server", "oauth": map[string]any{"clientId": "abc"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, set := servers["local"]["oauth"]; set {
		t.Errorf("stdio server got oauth: %#v", servers["local"])
	}
	if !strings.Contains(notes, "oauth") || !strings.Contains(notes, "local") {
		t.Errorf("want a note that oauth has no effect on a stdio server, got %q", notes)
	}
}
