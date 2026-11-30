package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// User sync agrees with project sync and lint --scope user: a hook on an
// event Cursor does not have stays out of ~/.cursor/hooks.json. The entry
// an older release wrote there leaves, the user's own entry under that
// event stays, and the target hook stays for the Claude Code copy.
func TestSyncUser_CursorLeavesOutAClaudeEventAndKeepsUserEntries(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	hooksFile := filepath.Join(home, ".cursor", "hooks.json")
	spec := filepath.Join(source, "hooks", "guard.yaml")
	// The same entry under preToolUse, then renamed in the file and the
	// state, is what an older release wrote and recorded.
	writeFile(t, spec, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: ./guard.sh\nx-cursor:\n  event: preToolUse\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(source, "state", "global.json"), hooksFile} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), `"preToolUse"`, `"PreToolUse"`)
		if path == hooksFile {
			// The user's own entry under the same event.
			text = strings.Replace(text, `"PreToolUse": [`, `"PreToolUse": [{"command": "mine"},`, 1)
		}
		writeFile(t, path, text)
	}
	if got := readUserJSON(t, hooksFile)["hooks"].(map[string]any)["PreToolUse"].([]any); len(got) != 2 {
		t.Fatalf("setup: want the user's entry and the old managed one under PreToolUse, got %v", got)
	}

	writeFile(t, spec, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: ./guard.sh\n")
	_, warnings, err := runUserAgentTest()
	if err != nil {
		t.Fatal(err)
	}
	hooks := readUserJSON(t, hooksFile)["hooks"].(map[string]any)
	pre, _ := hooks["PreToolUse"].([]any)
	if len(pre) != 1 || pre[0].(map[string]any)["command"] != "mine" {
		t.Errorf("PreToolUse = %v, want only the user's entry", pre)
	}
	if _, ok := hooks["sessionStart"]; !ok {
		t.Errorf("hooks = %v, want the sessionStart target hook for the Claude Code copy", hooks)
	}
	if !strings.Contains(warnings, `Cursor has no PreToolUse event, so sync leaves hook "guard" out of ~/.cursor/hooks.json`) {
		t.Errorf("warnings miss the note:\n%s", warnings)
	}
}

func TestSyncUser_CursorClaudeEventFailsUnderOnUnsupportedError(t *testing.T) {
	_, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\non-unsupported: error\n")
	writeFile(t, filepath.Join(source, "hooks", "guard.yaml"), "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: ./guard.sh\n")
	_, _, err := runUserAgentTest()
	if err == nil || !strings.Contains(err.Error(), `cursor: hook "guard" skipped (Cursor has no PreToolUse event)`) {
		t.Errorf("err = %v", err)
	}
}
