package qwen

import (
	"reflect"
	"strings"
	"testing"
)

func TestEmit_Hooks_ArgsUseExecForm(t *testing.T) {
	handler, note := emitQwenHook(t, map[string]any{
		"event": "PreToolUse", "command": "node", "shell": "bash",
		"args": []any{"${QWEN_PROJECT_DIR}/.qwen/hooks/check.js", "--mode", "a b"},
	})
	if handler["command"] != "node" {
		t.Errorf("command = %v", handler["command"])
	}
	want := []any{"${QWEN_PROJECT_DIR}/.qwen/hooks/check.js", "--mode", "a b"}
	if !reflect.DeepEqual(handler["args"], want) {
		t.Errorf("args = %v", handler["args"])
	}
	if !strings.Contains(note, "ignores shell") {
		t.Errorf("want a shell note, got %q", note)
	}
}

func TestEmit_Hooks_ArgsStayExecFormWhenCommandHasSpaces(t *testing.T) {
	handler, note := emitQwenHook(t, map[string]any{
		"event": "PreToolUse", "command": "node check.js", "args": []any{"a b"},
	})
	if handler["command"] != "node check.js" || !reflect.DeepEqual(handler["args"], []any{"a b"}) {
		t.Errorf("handler = %v", handler)
	}
	if strings.Contains(note, "folded") || !strings.Contains(note, `runs "node check.js" as one program`) {
		t.Errorf("want a one-program note and no fold note, got %q", note)
	}
}

func TestEmit_Hooks_ArgsFoldIntoDecisionWrapper(t *testing.T) {
	handler, _ := emitQwenHook(t, map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "node", "args": []any{"check.js"},
	})
	if handler["args"] != nil {
		t.Errorf("wrapped handler must not carry args: %v", handler)
	}
	if command, _ := handler["command"].(string); !strings.Contains(command, `check.js`) || !strings.Contains(command, "node") {
		t.Errorf("args not folded: %v", handler["command"])
	}
}
