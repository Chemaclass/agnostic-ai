package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// --format github was accepted at user scope and did nothing.
func TestSyncUserCheck_FormatGitHubPrintsAnAnnotationPerFile(t *testing.T) {
	home, source := syncedUserSkillAndRules(t)
	skill := filepath.Join(home, ".claude", "skills", "mine", "SKILL.md")
	editUserFile(t, skill, "Do it.", "Do it by hand.")
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule two.\n")
	instructions := filepath.ToSlash(filepath.Join(home, ".claude", "CLAUDE.md"))

	out, _, err := runUserAgentTest("--only", "claude", "--check", "--format", "github")
	if err == nil {
		t.Fatalf("--check passed on drift:\n%s", out)
	}
	want := "::error file=" + instructions + "::" + instructions + " drifted from specs; run agnostic-ai sync --scope user --only claude to reconcile, once nothing else stops sync\n" +
		"::error file=" + filepath.ToSlash(skill) + "::" + filepath.ToSlash(skill) + " was edited since the last user-level sync; move the edit into " + filepath.ToSlash(source) + ", then run agnostic-ai sync --scope user --only claude\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if strings.Contains(out, "user configuration: drift") {
		t.Errorf("the github format printed the human report:\n%s", out)
	}
}
