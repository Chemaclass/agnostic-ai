package spec

import "testing"

// A hook with decision: stdout blocks only as a foreground bash handler.
// The x-claude fields that would change that must not reach Claude Code,
// and the hook must still emit, so a guard is never dropped.
func TestNativeHook_DecisionHookIgnoresClaudeOverridesThatStopItBlocking(t *testing.T) {
	native := map[string]any{"async": true, "asyncRewake": "true", "shell": "powershell", "if": "Bash(git *)"}
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"x-claude": native, "x-codex": map[string]any{"shell": "powershell"},
	}}
	got, reason := e.NativeHook("claude")
	if reason != "" {
		t.Fatalf("the guard must still emit: %s", reason)
	}
	kept, _ := got.Meta["x-claude"].(map[string]any)
	for _, key := range []string{"async", "asyncRewake", "shell"} {
		if _, set := kept[key]; set {
			t.Errorf("x-claude.%s must not apply to a decision hook: %v", key, kept)
		}
	}
	if kept["if"] != "Bash(git *)" {
		t.Errorf("other x-claude fields must stay: %v", kept)
	}
	if len(native) != 4 {
		t.Errorf("the spec's own block must stay as written: %v", native)
	}
	if _, reason := e.NativeHook("codex"); reason != "" {
		t.Errorf("codex must still emit: %s", reason)
	}
}

func TestNativeHook_HookWithoutADecisionKeepsItsClaudeOverrides(t *testing.T) {
	e := Entry{Kind: KindHook, Name: "log", Meta: map[string]any{
		"on": "after-tool", "match": "shell", "command": "./log.sh",
		"x-claude": map[string]any{"async": true},
	}}
	got, reason := e.NativeHook("claude")
	if kept, _ := got.Meta["x-claude"].(map[string]any); reason != "" || kept["async"] != true {
		t.Errorf("want async kept, got %v (%s)", got.Meta, reason)
	}
}

// A top-level async with an override that clears it must not come back
// once the override is left out.
func TestNativeHook_DecisionHookIsNeverAsyncOnClaude(t *testing.T) {
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"async": true, "asyncRewake": true, "x-claude": map[string]any{"async": false},
	}}
	got, reason := e.NativeHook("claude")
	if reason != "" {
		t.Fatal(reason)
	}
	for _, key := range []string{"async", "asyncRewake"} {
		if _, set := got.Meta[key]; set {
			t.Errorf("%s must not reach Claude Code on a decision hook: %v", key, got.Meta)
		}
	}
	if e.Meta["async"] != true {
		t.Error("the spec's own meta must stay as written")
	}
}

// An explicit bash pin stays: it keeps the wrapper off PowerShell.
func TestNativeHook_DecisionHookKeepsABashPin(t *testing.T) {
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"x-claude": map[string]any{"shell": "bash"},
	}}
	got, _ := e.NativeHook("claude")
	if kept, _ := got.Meta["x-claude"].(map[string]any); kept["shell"] != "bash" {
		t.Errorf("want shell: bash kept, got %v", got.Meta)
	}
}

// No tool waits for a background hook, so the flags go on every target.
func TestNativeHook_DecisionHookIsForegroundOnEveryTarget(t *testing.T) {
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"async": true, "x-codex": map[string]any{"async": true},
	}}
	got, reason := e.NativeHook("codex")
	if reason != "" {
		t.Fatal(reason)
	}
	native, _ := got.Meta["x-codex"].(map[string]any)
	if _, set := got.Meta["async"]; set || native["async"] != nil {
		t.Errorf("async must not reach codex on a decision hook: %v", got.Meta)
	}
}

// A null override must not clear the bash pin the spec sets.
func TestNativeHook_DecisionHookKeepsATopLevelBashPinOverANullOverride(t *testing.T) {
	e := Entry{Kind: KindHook, Name: "guard", Meta: map[string]any{
		"on": "before-tool", "match": "shell", "decision": "stdout", "command": "./guard.sh",
		"shell": "bash", "x-claude": map[string]any{"shell": nil},
	}}
	got, _ := e.NativeHook("claude")
	native, _ := got.Meta["x-claude"].(map[string]any)
	if _, set := native["shell"]; set || got.Meta["shell"] != "bash" {
		t.Errorf("want the top-level bash pin kept and the null left out, got %v", got.Meta)
	}
}
