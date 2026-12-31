package opencode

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

func TestEmit_Agent_WebAccessAllowsExecuteAndKeepsShellAndEditsDenied(t *testing.T) {
	for _, meta := range []map[string]any{
		{"description": "d", "can": []any{"web"}},
		{"description": "d", "tools": []any{"WebFetch"}},
		{"description": "d", "tools": []any{"Read"}, "x-opencode": map[string]any{"permission": map[string]any{"webfetch": "allow"}}},
	} {
		got := emitAgent(t, emit.NewNotes(io.Discard), meta)
		if !strings.Contains(got, "  execute: allow\n") || !strings.Contains(got, "  \"*\": deny\n") {
			t.Errorf("%v: want execute allowed under the catch-all deny:\n%s", meta, got)
		}
		for _, key := range []string{"bash:", "edit:", "subagent:", "opencode_api:"} {
			if strings.Contains(got, key) {
				t.Errorf("%v: must not grant %s\n%s", meta, key, got)
			}
		}
	}
}

func TestEmit_Agent_WithoutWebFetchDoesNotWriteExecute(t *testing.T) {
	for _, meta := range []map[string]any{
		{"description": "d", "can": []any{"read", "shell", "edit"}},
		{"description": "d", "tools": []any{"WebSearch"}},
		{"description": "d", "can": []any{"web"}, "x-opencode": map[string]any{"permission": map[string]any{"webfetch": "deny"}}},
		{"description": "d"},
	} {
		if got := emitAgent(t, emit.NewNotes(io.Discard), meta); strings.Contains(got, "execute") {
			t.Errorf("%v: execute must not be written:\n%s", meta, got)
		}
	}
}

func TestEmit_Agent_XOpencodeExecuteWins(t *testing.T) {
	got := emitAgent(t, emit.NewNotes(io.Discard), map[string]any{
		"description": "d",
		"can":         []any{"web"},
		"x-opencode":  map[string]any{"permission": map[string]any{"execute": "deny"}},
	})
	if !strings.Contains(got, "execute: deny") || strings.Contains(got, "execute: allow") {
		t.Errorf("x-opencode.permission.execute must win:\n%s", got)
	}
}

func TestEmit_Agent_ProjectExecuteRuleWins(t *testing.T) {
	for projectConfig, want := range map[string]string{
		`{"permission":{"execute":"deny"}}`:  "  execute: deny\n",
		`{"permission":{"execute":"ask"}}`:   "  execute: ask\n",
		`{"permission":{"webfetch":"deny"}}`: "",
	} {
		dir := testutil.TempCwd(t)
		if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(projectConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		entry, problem := spec.Entry{Kind: spec.KindAgent, Name: "web", Meta: map[string]any{"description": "d", "can": []any{"web"}}, Body: "Body."}.NativeTools()
		if problem != "" {
			t.Fatalf("capability problem: %s", problem)
		}
		if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
			t.Fatal(err)
		}
		got := adaptertest.ReadFile(t, filepath.Join(dir, ".opencode/agents/web.md"))
		if want == "" {
			if strings.Contains(got, "execute") {
				t.Errorf("%s: execute must not be written:\n%s", projectConfig, got)
			}
		} else if !strings.Contains(got, want) {
			t.Errorf("%s: want %q in:\n%s", projectConfig, want, got)
		}
	}
}

func TestEmit_Agent_V2FileAllowsExecute(t *testing.T) {
	got := emitAgent(t, emit.NewNotes(io.Discard), map[string]any{"description": "d", "can": []any{"web"}, "disabled": false})
	if want := "- action: execute\n    effect: allow\n"; !strings.Contains(got, want) {
		t.Errorf("want %q in:\n%s", want, got)
	}
}
