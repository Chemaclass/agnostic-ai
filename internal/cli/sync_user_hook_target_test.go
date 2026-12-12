package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
)

func readUserJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return doc
}

// firstUserHandler returns the first handler of a Claude-shaped event.
func firstUserHandler(t *testing.T, doc map[string]any, event string) map[string]any {
	t.Helper()
	groups, _ := doc["hooks"].(map[string]any)[event].([]any)
	if len(groups) == 0 {
		t.Fatalf("no %s hooks in %v", event, doc)
	}
	handlers, _ := groups[0].(map[string]any)["hooks"].([]any)
	handler, _ := handlers[0].(map[string]any)
	return handler
}

func TestSyncUser_HooksCarryTheTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Join(home, "source"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "QODER_CONFIG_DIR"} {
		t.Setenv(name, "")
	}
	shared := filepath.Join(home, "source", "hooks", "guard.yaml")
	cursorHook := filepath.Join(home, "source", "hooks", "cursor-guard.yaml")
	writeFile(t, shared, "name: guard\nevent: SessionStart\ncommand: guard.sh\ntargets: [claude, codex, gemini, qoder]\n")
	writeFile(t, cursorHook, "name: cursor-guard\nevent: beforeShellExecution\ncommand: guard.sh\ntarget: cursor\n")
	only := []string{"sync", "--scope", "user", "--only", "claude,codex,cursor,gemini,qoder"}

	root := NewRootCmd("test")
	root.SetArgs(only)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	claude := readUserJSON(t, filepath.Join(home, ".claude", "settings.json"))
	if env, _ := claude["env"].(map[string]any); env["AGNOSTIC_AI_TARGET"] != "claude" {
		t.Errorf("claude env = %v", claude["env"])
	}
	if got := firstUserHandler(t, claude, "SessionStart")["command"]; got != "guard.sh" {
		t.Errorf("claude command = %v", got)
	}
	codex := firstUserHandler(t, readUserJSON(t, filepath.Join(home, ".codex", "hooks.json")), "SessionStart")
	if codex["command"] != "export AGNOSTIC_AI_TARGET=codex; guard.sh" || codex["commandWindows"] != "guard.sh" {
		t.Errorf("codex handler = %v", codex)
	}
	for target, path := range map[string]string{
		"gemini": filepath.Join(home, ".gemini", "settings.json"),
		"qoder":  filepath.Join(home, ".qoder", "settings.json"),
	} {
		handler := firstUserHandler(t, readUserJSON(t, path), "SessionStart")
		if env, _ := handler["env"].(map[string]any); env["AGNOSTIC_AI_TARGET"] != target || handler["command"] != "guard.sh" {
			t.Errorf("%s handler = %v", target, handler)
		}
	}
	cursorDoc := readUserJSON(t, filepath.Join(home, ".cursor", "hooks.json"))
	starts, _ := cursorDoc["hooks"].(map[string]any)["sessionStart"].([]any)
	var found bool
	for _, entry := range starts {
		found = found || entry.(map[string]any)["command"] == cursor.HookTargetCommand
	}
	if !found {
		t.Errorf("cursor sessionStart has no target hook: %v", starts)
	}

	root = NewRootCmd("test")
	root.SetArgs(append(only, "--check"))
	if err := root.Execute(); err != nil {
		t.Fatalf("check after sync: %v", err)
	}

	for _, path := range []string{shared, cursorHook} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	root = NewRootCmd("test")
	root.SetArgs(only)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(home, ".claude", "settings.json"),
		filepath.Join(home, ".cursor", "hooks.json"),
		filepath.Join(home, ".codex", "hooks.json"),
	} {
		if data, err := os.ReadFile(path); err == nil {
			t.Errorf("%s left behind: %s", path, data)
		}
	}
}

func TestSyncUser_ClaudeTargetEnvKeepsTheUsersKeyOrder(t *testing.T) {
	home, source := userAgentTestHome(t)
	settings := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, settings, `{"env": {"ZED": "1", "ALPHA": "2"}}`+"\n")
	writeFile(t, filepath.Join(source, "hooks", "stop.yaml"), "name: stop\nevent: Stop\ncommand: done.sh\ntarget: claude\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	zed, alpha, target := strings.Index(got, `"ZED"`), strings.Index(got, `"ALPHA"`), strings.Index(got, `"AGNOSTIC_AI_TARGET"`)
	if zed < 0 || zed > alpha || alpha > target {
		t.Errorf("env keys reordered:\n%s", got)
	}
}

func TestSyncUser_RecoversCodexHandoffHooksAfterStateLoss(t *testing.T) {
	legacy := readUserJSON(t, "testdata/codex-handoff-before-4460.json")
	legacy["SessionEnd"] = legacy["PreCompact"]
	home, source := userAgentTestHome(t)
	config := filepath.Join(source, "agnostic-ai.yaml")
	path := filepath.Join(home, ".codex", "hooks.json")
	writeFile(t, config, "version: 1\ntargets: [codex]\nbuiltins: [handoff-hook]\n")
	syncHooks := func(args ...string) {
		t.Helper()
		if _, _, err := runUserAgentTest(args...); err != nil {
			t.Fatal(err)
		}
	}
	syncHooks()
	doc := readUserJSON(t, path)
	hooks := doc["hooks"].(map[string]any)
	for event, groups := range hooks {
		current := groups.([]any)[0]
		raw, err := json.Marshal(legacy[event])
		if err != nil {
			t.Fatal(err)
		}
		edited := strings.Replace(string(raw), "handoff_resolve_root", "custom_root", 1)
		hooks[event] = []any{legacy[event], json.RawMessage(edited), current}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(raw))
	if err := os.Remove(filepath.Join(source, "state", "global.json")); err != nil {
		t.Fatal(err)
	}
	syncHooks()
	syncHooks("--check")
	for event, groups := range readUserJSON(t, path)["hooks"].(map[string]any) {
		if len(groups.([]any)) != 2 {
			t.Errorf("%s should keep the edited hook and one current hook", event)
		}
	}
	writeFile(t, config, "version: 1\ntargets: [codex]\nbuiltins: []\n")
	syncHooks()
	doc = readUserJSON(t, path)
	for _, event := range []string{"SessionStart", "SessionEnd", "PreCompact"} {
		if len(doc["hooks"].(map[string]any)[event].([]any)) != 1 || !strings.Contains(firstUserHandler(t, doc, event)["command"].(string), "custom_root") {
			t.Errorf("%s should keep only the edited hook", event)
		}
	}
}

func TestSyncUser_CodexHandoffKeepsCustomTimeoutAfterStateLoss(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\nbuiltins: [handoff-hook]\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "hooks.json")
	doc := readUserJSON(t, path)
	hooks := doc["hooks"].(map[string]any)
	custom := readUserJSON(t, path)
	firstUserHandler(t, custom, "SessionStart")["timeout"] = 123
	hooks["SessionStart"] = append(hooks["SessionStart"].([]any), custom["hooks"].(map[string]any)["SessionStart"].([]any)[0])
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(raw))
	if err := os.Remove(filepath.Join(source, "state", "global.json")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--check"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\nbuiltins: []\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	doc = readUserJSON(t, path)
	if len(doc["hooks"].(map[string]any)["SessionStart"].([]any)) != 1 || firstUserHandler(t, doc, "SessionStart")["timeout"] != float64(123) {
		t.Error("only the custom timeout hook should remain")
	}
}
