package qwen

import (
	"io"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A decision hook must run in the foreground, also when its handlers
// are written natively under x-qwen.hooks.
func TestNativeHookHandlers_DecisionHookDropsNestedAsync(t *testing.T) {
	raw := []any{map[string]any{"type": "command", "command": "./guard.sh", "async": true, "name": "guard"}}
	decision := nativeHookHandlers(spec.Entry{Kind: spec.KindHook, Name: "guard", PortableDecision: true}, raw, emit.NewNotes(io.Discard))
	if len(decision) != 1 {
		t.Fatalf("want one handler, got %d", len(decision))
	}
	if _, set := decision[0]["async"]; set || decision[0]["name"] != "guard" {
		t.Errorf("want async dropped and other fields kept, got %v", decision[0])
	}
	plain := nativeHookHandlers(spec.Entry{Kind: spec.KindHook, Name: "log"}, raw, emit.NewNotes(io.Discard))
	if len(plain) != 1 || plain[0]["async"] != true {
		t.Errorf("a hook without a decision keeps async, got %v", plain)
	}
	if raw[0].(map[string]any)["async"] != true {
		t.Error("the spec's own handler must stay as written")
	}
}
