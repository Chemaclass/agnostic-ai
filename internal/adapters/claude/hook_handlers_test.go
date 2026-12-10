package claude

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_PreservesStableNativeHookHandlers(t *testing.T) {
	testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "http", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "type": "http", "url": "https://example.test/check", "headers": map[string]any{"Authorization": "Bearer $TOKEN"}, "allowedEnvVars": []any{"TOKEN"}, "timeout": 15, "statusMessage": "Checking request", "if": "Bash(git *)"}},
		{Kind: spec.KindHook, Name: "mcp", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "type": "mcp_tool", "server": "checks", "tool": "verify", "input": map[string]any{"path": "${tool_input.file_path}"}}},
		{Kind: spec.KindHook, Name: "prompt", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "type": "prompt", "prompt": "Allow read-only commands.", "model": "example-model", "once": true, "continueOnBlock": true}},
		{Kind: spec.KindHook, Name: "command", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "echo", "args": []any{"checked"}}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []map[string]any `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, group := range doc.Hooks["PreToolUse"] {
		for _, handler := range group.Hooks {
			kind, _ := handler["type"].(string)
			got[kind] = handler
		}
	}
	want := map[string]map[string]any{
		"http":     {"type": "http", "url": "https://example.test/check", "headers": map[string]any{"Authorization": "Bearer $TOKEN"}, "allowedEnvVars": []any{"TOKEN"}, "timeout": float64(15), "statusMessage": "Checking request", "if": "Bash(git *)"},
		"mcp_tool": {"type": "mcp_tool", "server": "checks", "tool": "verify", "input": map[string]any{"path": "${tool_input.file_path}"}},
		"prompt":   {"type": "prompt", "prompt": "Allow read-only commands.", "model": "example-model", "once": true, "continueOnBlock": true},
		"command":  {"type": "command", "command": "echo", "args": []any{"checked"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("native handlers = %#v, want %#v", got, want)
	}
}

func TestHookHandlers_PromptContinueOnBlockFalseKeepsNativeDefault(t *testing.T) {
	handlers := hookHandlers(spec.Entry{Kind: spec.KindHook, Meta: map[string]any{
		"type": "prompt", "prompt": "Check the request.", "continueOnBlock": false,
	}})
	if len(handlers) != 1 {
		t.Fatalf("handlers = %#v", handlers)
	}
	if handlers[0].ContinueOnBlock {
		t.Error("continueOnBlock false became true")
	}
}

func TestHookHandlers_WritesOnFailure(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		want string
	}{
		{"command", map[string]any{"command": "guard.sh", "failClosed": true}, "block"},
		{"http", map[string]any{"type": "http", "url": "https://example.test/check", "failClosed": true}, "block"},
		{"mcp_tool failClosed from an older import", map[string]any{"type": "mcp_tool", "server": "s", "tool": "t", "failClosed": true}, "block"},
		{"prompt failClosed from an older import", map[string]any{"type": "prompt", "prompt": "Check it.", "failClosed": true}, "block"},
		{"http keeps x-claude value", map[string]any{"type": "http", "url": "https://example.test/check", "x-claude": map[string]any{"onFailure": "allow"}}, "allow"},
		{"command keeps x-claude value", map[string]any{"command": "guard.sh", "x-claude": map[string]any{"onFailure": "allow"}}, "allow"},
		{"failClosed wins over x-claude value", map[string]any{"command": "guard.sh", "failClosed": true, "x-claude": map[string]any{"onFailure": "allow"}}, "block"},
		{"unset keeps the native default", map[string]any{"command": "guard.sh"}, ""},
		{"false keeps the native default", map[string]any{"command": "guard.sh", "failClosed": false}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			handlers := hookHandlers(spec.Entry{Kind: spec.KindHook, Meta: c.meta})
			if len(handlers) != 1 {
				t.Fatalf("handlers = %#v", handlers)
			}
			if got := handlers[0].OnFailure; got != c.want {
				t.Errorf("onFailure = %q, want %q", got, c.want)
			}
		})
	}
}
