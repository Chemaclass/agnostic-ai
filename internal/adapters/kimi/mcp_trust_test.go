package kimi

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func trustedServer() spec.Entry {
	return spec.Entry{Kind: spec.KindMCP, Name: "docs", Meta: map[string]any{"command": "node", "x-kimi": map[string]any{"trustReadOnlyHint": true}}}
}

func TestMCP_UserServerKeepsTrustReadOnlyHint(t *testing.T) {
	got, err := (Adapter{}).CheckedUserMCPServers([]spec.Entry{trustedServer()}, emit.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	if server, _ := got["docs"].(map[string]any); server["trustReadOnlyHint"] != true {
		t.Errorf("docs = %#v", got["docs"])
	}
}

func TestEmit_LeavesTrustReadOnlyHintOutOfProjectMCPFiles(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	cfg := &config.Config{Outputs: map[string]config.Output{"kimi": {RootMCPFile: ".mcp.json"}}}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{trustedServer()}), cfg, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	for _, path := range []string{".kimi-code/mcp.json", ".mcp.json"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "trustReadOnlyHint") || !strings.Contains(string(data), `"node"`) {
			t.Errorf("%s: %s", path, data)
		}
	}
	if !strings.Contains(buf.String(), "trustReadOnlyHint") {
		t.Errorf("no note: %q", buf.String())
	}
}

func TestMCP_TrustReadOnlyHintNeedsAFullBooleanEntry(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		want string
	}{
		"partial override": {map[string]any{"disabled": true, "x-kimi": map[string]any{"trustReadOnlyHint": true}}, "remove trustReadOnlyHint"},
		"not a boolean":    {map[string]any{"command": "node", "x-kimi": map[string]any{"trustReadOnlyHint": "yes"}}, "trustReadOnlyHint must be a boolean"},
	} {
		_, err := (Adapter{}).CheckedUserMCPServers([]spec.Entry{{Kind: spec.KindMCP, Name: "docs", Meta: tc.meta}}, emit.DiscardNotes)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}
