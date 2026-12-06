package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An overlay folder holding a Git file restores its other files, and
// the dry run plans what the real run writes (#4776).
func TestUseDryRun_RestoresAnOverlayFolderHoldingAGitFile(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "AGENTS.md", "# Agents\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# Project\n")
	writeFile(t, ".agnostic-ai/overlays/claude/README.md", "readme\n")
	writeFile(t, ".agnostic-ai/overlays/claude/.git", "gitdir: /nowhere\n")

	out := assertDryRunMatchesRealRun(t, dir, "claude")
	if !strings.Contains(out, filepath.Join(".claude", "README.md")) {
		t.Errorf("the plan leaves out the overlay file:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".claude", ".git")); err == nil {
		t.Error("the real run wrote the Git file into the tool folder")
	}
}
