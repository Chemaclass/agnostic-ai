package goose

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_HooksWritesOpenPlugin(t *testing.T) {
	dir := testutil.TempCwd(t)
	hooks := []spec.Entry{
		{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "^developer__shell$", "command": "./scripts/guard.sh", "timeout": 12,
			"x-goose": map[string]any{"on_failure": "block"},
		}},
		{Kind: spec.KindHook, Name: "observe", Meta: map[string]any{
			"event": "PreToolUseResult", "command": "./scripts/observe.sh",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(hooks), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	manifestPath := filepath.Join(dir, ".agents/plugins/agnostic-ai/plugin.json")
	var manifest map[string]any
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["name"] != "agnostic-ai" {
		t.Errorf("manifest name = %#v", manifest["name"])
	}

	hooksPath := filepath.Join(dir, defaultHooksFile)
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type      string `json:"type"`
				Command   string `json:"command"`
				Timeout   int    `json:"timeout"`
				OnFailure string `json:"on_failure"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	data, err = os.ReadFile(hooksPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	guard := doc.Hooks["PreToolUse"][0]
	if guard.Matcher != "^developer__shell$" || guard.Hooks[0].Type != "command" || guard.Hooks[0].Timeout != 12 || guard.Hooks[0].OnFailure != "block" {
		t.Errorf("guard hook = %#v", guard)
	}
	if _, ok := doc.Hooks["PreToolUseResult"]; !ok {
		t.Errorf("PreToolUseResult missing: %#v", doc.Hooks)
	}
}

func TestEmit_HooksFileOverrideMovesManifestWithPlugin(t *testing.T) {
	dir := testutil.TempCwd(t)
	cfg := &config.Config{Outputs: map[string]config.Output{"goose": {HooksFile: "custom/checks/hooks/hooks.json"}}}
	bundle := spec.NewBundle([]spec.Entry{{Kind: spec.KindHook, Name: "stop", Meta: map[string]any{"event": "Stop", "command": "true"}}})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), bundle, cfg, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"custom/checks/plugin.json", "custom/checks/hooks/hooks.json"} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Errorf("missing %s: %v", path, err)
		}
	}
}

func TestEmit_CopiesSharedHookScriptWithAnotherToolsRoot(t *testing.T) {
	testutil.TempCwd(t)
	const body = "#!/bin/sh\nexit 0\n"
	if err := os.MkdirAll(".agnostic-ai/scripts", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".agnostic-ai/scripts/guard.sh", []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	bundle := spec.NewBundle([]spec.Entry{{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"event":   "PreToolUse",
		"command": `sh "$GEMINI_PROJECT_DIR/.agnostic-ai/scripts/guard.sh"`,
	}}})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), bundle, &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.ToSlash(filepath.Join(filepath.Dir(defaultHooksFile), "guard.sh"))
	if got, err := os.ReadFile(path); err != nil || string(got) != body {
		t.Errorf("copied script at %s = %q, %v", path, got, err)
	}
	config, err := os.ReadFile(defaultHooksFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), "$GEMINI_PROJECT_DIR/"+path) {
		t.Errorf("hook does not refer to copied script %s:\n%s", path, config)
	}
}

func TestEmit_HooksFileOverrideRequiresPluginLayout(t *testing.T) {
	testutil.TempCwd(t)
	cfg := &config.Config{Outputs: map[string]config.Output{"goose": {HooksFile: "custom/hooks.json"}}}
	bundle := spec.NewBundle([]spec.Entry{{Kind: spec.KindHook, Name: "stop", Meta: map[string]any{"event": "Stop", "command": "true"}}})
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), bundle, cfg, false)
	if err == nil || !strings.Contains(err.Error(), "must end in hooks/hooks.json") {
		t.Fatalf("Emit() error = %v, want plugin layout error", err)
	}
}

func TestEmit_OnFailureIsLimitedToPreToolUse(t *testing.T) {
	dir := testutil.TempCwd(t)
	notes := emit.NewNotes(io.Discard)
	bundle := spec.NewBundle([]spec.Entry{{Kind: spec.KindHook, Name: "stop", Meta: map[string]any{
		"event": "Stop", "command": "true", "x-goose": map[string]any{"on_failure": "block"},
	}}})
	if err := New().Emit(emit.NewSession(notes), bundle, &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, defaultHooksFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "on_failure") {
		t.Errorf("Stop hook must omit PreToolUse-only on_failure: %s", data)
	}
	if notes.PendingCoverageNotesCount() != 1 {
		t.Fatalf("expected one coverage note for misplaced on_failure")
	}
}

func TestEmit_FailClosedWritesOnFailureBlockOnPreToolUse(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		want string
		note int
	}{
		{"pretooluse", map[string]any{"event": "PreToolUse", "command": "./g.sh", "failClosed": true}, `"on_failure": "block"`, 0},
		{"explicit allow wins", map[string]any{"event": "PreToolUse", "command": "./g.sh", "failClosed": true, "x-goose": map[string]any{"on_failure": "allow"}}, `"on_failure": "allow"`, 0},
		{"stop", map[string]any{"event": "Stop", "command": "./g.sh", "failClosed": true}, "", 1},
		{"no failClosed", map[string]any{"event": "PreToolUse", "command": "./g.sh"}, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			notes := emit.NewNotes(io.Discard)
			bundle := spec.NewBundle([]spec.Entry{{Kind: spec.KindHook, Name: "g", Meta: tc.meta}})
			if err := New().Emit(emit.NewSession(notes), bundle, &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, defaultHooksFile))
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && strings.Contains(string(data), "on_failure") {
				t.Errorf("unexpected on_failure: %s", data)
			}
			if tc.want != "" && !strings.Contains(string(data), tc.want) {
				t.Errorf("want %s in %s", tc.want, data)
			}
			if got := notes.PendingCoverageNotesCount(); got != tc.note {
				t.Errorf("notes = %d, want %d", got, tc.note)
			}
		})
	}
}

func TestUserHooksFile_FailClosedWritesOnFailureBlock(t *testing.T) {
	hooks := []spec.Entry{{Kind: spec.KindHook, Name: "g", Meta: map[string]any{"event": "PreToolUse", "command": "true", "failClosed": true}}}
	data, err := UserHooksFile(hooks, "/home/u/.agents/plugins/agnostic-ai-global/hooks", emit.NewNotes(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"on_failure": "block"`) {
		t.Errorf("user hooks file lacks on_failure: %s", data)
	}
}
