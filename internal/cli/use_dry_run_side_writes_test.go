package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A spec that takes over a JSON value the user wrote makes the sync save
// the file as <file>.bak first, and the plan says so (#4188).
func TestUseDryRun_PlansTheBackupOfAReplacedHandValue(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [opencode, codex]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, "opencode.json", `{"permission": {"read": "ask", "edit": "ask"}}`+"\n")
	writeFile(t, ".agnostic-ai/settings/policy.yaml", "permissions:\n  allow: [Read]\n")

	out := assertDryRunMatchesRealRun(t, dir, "gemini")

	if !strings.Contains(out, "  would save the value you wrote in opencode.json as opencode.json.bak\n") {
		t.Errorf("the plan misses the backup of the replaced value:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "opencode.json.bak")); err != nil {
		t.Errorf("the real run kept no backup: %v", err)
	}
}
