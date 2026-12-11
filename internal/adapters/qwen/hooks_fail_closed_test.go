package qwen

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func emitQwenHook(t *testing.T, meta map[string]any) (map[string]any, string) {
	t.Helper()
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: meta}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	raw, err := os.ReadFile(".qwen/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []map[string]any `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, groups := range doc.Hooks {
		return groups[0].Hooks[0], buf.String()
	}
	t.Fatalf("no hook written:\n%s", raw)
	return nil, ""
}

// Qwen Code 0.29.4: command and HTTP hooks can set `onFailure: "block"`,
// which turns a failure on eight events into a blocking decision.
func TestEmit_Hooks_FailClosedWritesOnFailureBlock(t *testing.T) {
	for _, event := range []string{"PreToolUse", "PostToolUse", "PostToolBatch", "UserPromptSubmit", "UserPromptExpansion", "PreCompact", "PermissionRequest", "TodoCreated"} {
		for name, meta := range map[string]map[string]any{
			"command": {"command": "./guard.sh"},
			"http":    {"type": "http", "url": "https://example.com/hook"},
		} {
			meta["event"], meta["failClosed"] = event, true
			handler, note := emitQwenHook(t, meta)
			if handler["onFailure"] != "block" {
				t.Errorf("%s %s: onFailure missing: %v", event, name, handler)
			}
			if strings.Contains(note, "failClosed") {
				t.Errorf("%s %s: unexpected note %q", event, name, note)
			}
		}
	}
}

func TestEmit_Hooks_FailClosedUnsetLeavesOnFailureOut(t *testing.T) {
	handler, _ := emitQwenHook(t, map[string]any{"event": "PreToolUse", "command": "./guard.sh"})
	if _, ok := handler["onFailure"]; ok {
		t.Errorf("onFailure must stay absent: %v", handler)
	}
}

func TestEmit_Hooks_FailClosedWhereQwenIgnoresItIsNotedAndLeftOut(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"Stop event":         {"event": "Stop", "command": "./guard.sh"},
		"SessionStart event": {"event": "SessionStart", "command": "./guard.sh"},
		"prompt handler":     {"event": "PreToolUse", "type": "prompt", "prompt": "Check it"},
	} {
		meta["failClosed"] = true
		handler, note := emitQwenHook(t, meta)
		if _, ok := handler["onFailure"]; ok {
			t.Errorf("%s: onFailure must stay out: %v", name, handler)
		}
		if !strings.Contains(note, "failClosed") {
			t.Errorf("%s: want a failClosed note, got %q", name, note)
		}
	}
}
