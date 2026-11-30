package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A clean home: the first user sync writes the sessionStart target hook
// for the Claude Code copy, and a second sync changes nothing.
func TestSyncUser_CursorFreshHomeWritesTheTargetHookForAClaudeCopy(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	writeFile(t, filepath.Join(source, "hooks", "guard.yaml"), "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: ./guard.sh\n")
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	hooksFile := filepath.Join(home, ".cursor", "hooks.json")
	first, err := os.ReadFile(hooksFile)
	if err != nil || !strings.Contains(string(first), "AGNOSTIC_AI_TARGET") || strings.Contains(string(first), "PreToolUse") {
		t.Fatalf("first sync must write only the target hook: %v\n%s", err, first)
	}
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if second, err := os.ReadFile(hooksFile); err != nil || string(second) != string(first) {
		t.Errorf("second sync changed the file: %v\n%s", err, second)
	}
}
