package qoder

import (
	"io"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// An import made before `qoder_url` moved under x-qoder left it at the
// top level of the spec. Sync must still write the gateway route.
func TestUserMCPServers_ReadsALegacyTopLevelGatewayURL(t *testing.T) {
	entry := func(meta map[string]any) spec.Entry {
		meta["type"] = "http"
		meta["url"] = "https://example.invalid/mcp"
		return spec.Entry{Kind: spec.KindMCP, Name: "routed", Meta: meta}
	}
	cases := map[string]struct {
		meta map[string]any
		want string
	}{
		"legacy":   {map[string]any{"qoder_url": "https://old.example.invalid/mcp"}, "https://old.example.invalid/mcp"},
		"override": {map[string]any{"qoder_url": "https://old.example.invalid/mcp", "x-qoder": map[string]any{"qoder_url": "https://new.example.invalid/mcp"}}, "https://new.example.invalid/mcp"},
	}
	for name, tc := range cases {
		servers := (Adapter{}).UserMCPServers([]spec.Entry{entry(tc.meta)}, emit.NewNotes(io.Discard))
		server, _ := servers["routed"].(map[string]any)
		if got := server["qoder_url"]; got != tc.want {
			t.Errorf("%s: qoder_url = %#v, want %s (server: %#v)", name, got, tc.want, server)
		}
	}
}
