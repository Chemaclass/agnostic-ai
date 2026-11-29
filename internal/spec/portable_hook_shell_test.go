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
}
