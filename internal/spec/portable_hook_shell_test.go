package spec

import "testing"

// decision: stdout runs through a bash wrapper, so a PowerShell handler
// set for one target must be refused there like a top-level one.
func TestNativeHook_RefusesATargetPowerShellOverrideWithADecision(t *testing.T) {
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"x-claude": map[string]any{"shell": "powershell"},
	}}
	if _, reason := e.NativeHook("claude"); reason == "" {
		t.Error("want claude to refuse the PowerShell override")
	}
	if _, reason := e.NativeHook("codex"); reason != "" {
		t.Errorf("codex has no override and must still emit: %s", reason)
	}
	// Codex does not read shell, so its own override changes nothing.
	e.Meta["x-codex"] = map[string]any{"shell": "powershell"}
	if _, reason := e.NativeHook("codex"); reason != "" {
		t.Errorf("codex ignores shell and must still emit: %s", reason)
	}
}

// A background hook cannot block, so a decision hook refuses the flags
// that would make it one on Claude Code.
func TestNativeHook_RefusesABackgroundClaudeOverrideWithADecision(t *testing.T) {
	for _, key := range []string{"async", "asyncRewake"} {
		for _, value := range []any{true, "true"} {
			e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
				"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
				"x-claude": map[string]any{key: value},
			}}
			if _, reason := e.NativeHook("claude"); reason == "" {
				t.Errorf("want claude to refuse x-claude.%s: %v", key, value)
			}
		}
	}
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"x-claude": map[string]any{"async": nil, "asyncRewake": false},
	}}
	if _, reason := e.NativeHook("claude"); reason != "" {
		t.Errorf("a cleared flag must still emit: %s", reason)
	}
}
