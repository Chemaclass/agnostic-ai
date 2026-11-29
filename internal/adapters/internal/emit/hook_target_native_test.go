package emit

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A hook may set Claude Code's own handler fields under `x-claude`, so
// other tools never see them. The shared resolver must apply them.
func TestTargetHook_AppliesClaudeOnlyKeys(t *testing.T) {
	h := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"event": "PreToolUse", "matcher": "Bash", "command": "echo base", "async": true,
		"x-claude": map[string]any{"if": "Bash(git *)", "once": true, "shell": "bash", "async": nil},
	}}
	got := TargetHook("claude", h).Meta
	if got["if"] != "Bash(git *)" || got["once"] != true || got["shell"] != "bash" {
		t.Errorf("x-claude keys not applied: %v", got)
	}
	if HookBoolMeta(got, "async") {
		t.Errorf("a null x-claude.async must turn the portable value off: %v", got)
	}
	if _, set := h.Meta["if"]; set {
		t.Error("the spec's own meta must stay as written")
	}
	if other := TargetHook("codex", h).Meta; other["if"] != nil || !HookBoolMeta(other, "async") {
		t.Errorf("another target must not see x-claude keys: %v", other)
	}
}

// Every writer must get a real boolean, also from a quoted YAML value.
func TestTargetHook_ClaudeFlagsBecomeBooleans(t *testing.T) {
	h := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"event": "Stop", "command": "x",
		"x-claude": map[string]any{"async": "true", "once": "false"},
	}}
	got := TargetHook("claude", h).Meta
	if got["async"] != true || got["once"] != false {
		t.Errorf("want async true and once false as booleans, got %#v and %#v", got["async"], got["once"])
	}
}

// A list under x-claude.if is a mistake. It must not replace, and so
// remove, the condition the hook already has.
func TestTargetHook_NonTextClaudeConditionKeepsThePortableOne(t *testing.T) {
	h := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
		"event": "PreToolUse", "command": "x", "if": "Bash(git *)",
		"x-claude": map[string]any{"if": []any{"Bash(rm *)"}, "once": true},
	}}
	got := TargetHook("claude", h).Meta
	if got["if"] != "Bash(git *)" || got["once"] != true {
		t.Errorf("want the portable condition kept and once applied, got %v", got)
	}
}
