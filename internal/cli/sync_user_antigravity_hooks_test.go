package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSyncUser_AntigravityMergesOnlyExplicitHomeHooks(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [antigravity]\nbuiltins: [memory, approvals]\n")
	path := filepath.Join(home, ".gemini", "config", "hooks.json")
	original := "{  \"manual\": { \"Stop\": [ {\"type\": \"command\", \"command\": \"echo keep\"} ] }  }\n"
	writeFile(t, path, original)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	specs := filepath.Join(source, "hooks")
	writeFile(t, filepath.Join(specs, "untargeted.yaml"), "name: untargeted\nevent: PreToolUse\ncommand: echo untargeted\nx-antigravity: {matcher: run_command}\n")
	writeFile(t, filepath.Join(specs, "excluded.yaml"), "name: excluded\ntargets: [antigravity]\ntarget-exclude: antigravity\nevent: Stop\ncommand: echo excluded\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Fatalf("untargeted hooks changed %s: %q", path, got)
	}

	selected := filepath.Join(specs, "check.yaml")
	writeFile(t, selected, "name: check\ntargets: [antigravity]\nevent: PreToolUse\nmatcher: run_command\ncommand: sh .agnostic-ai/scripts/check.sh\ntimeout: 7\ndisabled: true\n")
	writeFile(t, filepath.Join(source, "scripts", "check.sh"), "#!/bin/sh\nprintf checked\n")
	if _, warnings, err := runUserAgentTest(); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	doc := readUserJSON(t, path)
	def, _ := doc["check"].(map[string]any)
	if len(doc) != 2 || doc["manual"] == nil || def["enabled"] != false {
		t.Fatalf("hook definitions = %v", doc)
	}
	groups, _ := def["PreToolUse"].([]any)
	if len(groups) != 1 {
		t.Fatalf("hook groups = %v", groups)
	}
	group := groups[0].(map[string]any)
	script := filepath.Join(home, ".gemini", "config", "hooks", "check.sh")
	hook := group["hooks"].([]any)[0].(map[string]any)
	command, ok := hook["command"].(string)
	paths := map[string]bool{}
	collectLegacyHookPaths(paths, command)
	if group["matcher"] != "run_command" || hook["type"] != "command" || hook["timeout"] != float64(7) ||
		!ok || !paths[script] {
		t.Errorf("hook group = %v", group)
	}
	if got := readFile(t, script); !strings.Contains(got, "printf checked") {
		t.Errorf("copied script = %q", got)
	}
	if _, _, err := runUserAgentTest("--check"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(selected); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("after remove = %q, want %q", got, original)
	}
	if _, err := os.Stat(script); !os.IsNotExist(err) {
		t.Errorf("copied script after remove: %v, want no file", err)
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSyncUser_AntigravityCreatesAndRemovesNamedHooksFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".gemini", "config", "hooks.json")
	hook := filepath.Join(source, "hooks", "start.yaml")
	writeFile(t, hook, "name: start\ntarget: antigravity\nevent: SessionStart\ncommand: echo ready\n")
	if _, _, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatal(err)
	}
	if start, _ := readUserJSON(t, path)["start"].(map[string]any); start["SessionStart"] == nil {
		t.Errorf("SessionStart definition = %v", start)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("after remove: %v, want no file", err)
	}
}
