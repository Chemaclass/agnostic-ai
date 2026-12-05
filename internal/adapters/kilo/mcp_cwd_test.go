package kilo

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func emitKiloMCPs(t *testing.T, entries ...spec.Entry) (servers map[string]map[string]any, notes string) {
	t.Helper()
	testutil.TempCwd(t)
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	var out strings.Builder
	previous := emit.Warner()
	emit.SetWarner(&out)
	t.Cleanup(func() { emit.SetWarner(previous) })
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()
	var got struct {
		Servers map[string]map[string]any `json:"mcp"`
	}
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, "kilo.jsonc")), &got); err != nil {
		t.Fatal(err)
	}
	return got.Servers, out.String()
}

func TestEmit_MCPStdioWritesCwd(t *testing.T) {
	servers, notes := emitKiloMCPs(t,
		spec.Entry{Kind: spec.KindMCP, Name: "plain", Meta: map[string]any{"command": "./server", "cwd": "tools/mcp"}},
		spec.Entry{Kind: spec.KindMCP, Name: "custom", Meta: map[string]any{"command": "./server", "cwd": "tools/mcp", "x-kilo": map[string]any{"cwd": "other"}}},
		spec.Entry{Kind: spec.KindMCP, Name: "native", Meta: map[string]any{"command": "./server", "x-kilo": map[string]any{"cwd": "native"}}},
		spec.Entry{Kind: spec.KindMCP, Name: "unset", Meta: map[string]any{"command": "./server"}},
	)
	for name, want := range map[string]string{"plain": "tools/mcp", "custom": "other", "native": "native"} {
		if servers[name]["cwd"] != want {
			t.Errorf("%s cwd = %#v, want %q", name, servers[name]["cwd"], want)
		}
	}
	if _, exists := servers["unset"]["cwd"]; exists {
		t.Errorf("cwd written without a source value: %#v", servers["unset"])
	}
	if strings.Contains(notes, "cwd") {
		t.Errorf("unexpected cwd note: %s", notes)
	}
}

func TestEmit_MCPRemoteCwdGetsANote(t *testing.T) {
	servers, notes := emitKiloMCPs(t,
		spec.Entry{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "cwd": "tools"}},
	)
	if _, exists := servers["remote"]["cwd"]; exists {
		t.Errorf("remote server got cwd: %#v", servers["remote"])
	}
	if !strings.Contains(notes, "remote") || !strings.Contains(notes, "cwd") {
		t.Errorf("want a note that cwd has no effect on remote; got %q", notes)
	}
}
