package grok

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

func emitGrokHook(t *testing.T, meta map[string]any) (map[string]any, string) {
	t.Helper()
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: meta}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	raw, err := os.ReadFile(".grok/hooks/guard.json")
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

// Grok Build documents `"failClosed": true` on a hook: a run that times out,
// crashes, or returns unreadable output denies the action. It applies to
// PreToolUse and UserPromptSubmit only (docs.grok.com/build/features/hooks).
func TestEmit_Hooks_FailClosedWritesTheNativeKeyOnGatingEvents(t *testing.T) {
	for _, event := range []string{"PreToolUse", "UserPromptSubmit"} {
		handler, note := emitGrokHook(t, map[string]any{"event": event, "command": "./guard.sh", "failClosed": true})
		if handler["failClosed"] != true {
			t.Errorf("%s: failClosed missing: %v", event, handler)
		}
		if strings.Contains(note, "failClosed") {
			t.Errorf("%s: unexpected note %q", event, note)
		}
	}
}

func TestEmit_Hooks_FailClosedUnsetLeavesTheKeyOut(t *testing.T) {
	handler, _ := emitGrokHook(t, map[string]any{"event": "PreToolUse", "command": "./guard.sh"})
	if _, ok := handler["failClosed"]; ok {
		t.Errorf("failClosed must stay absent: %v", handler)
	}
}

func TestEmit_Hooks_FailClosedOnOtherEventsIsNotedAndLeftOut(t *testing.T) {
	handler, note := emitGrokHook(t, map[string]any{"event": "Stop", "command": "./guard.sh", "failClosed": true})
	if _, ok := handler["failClosed"]; ok {
		t.Errorf("Grok ignores failClosed on Stop: %v", handler)
	}
	if !strings.Contains(note, "failClosed") {
		t.Errorf("want a failClosed note, got %q", note)
	}
}
