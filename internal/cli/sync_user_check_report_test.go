package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// syncedUserSkillAndRules syncs a user rule file and skill for claude,
// the base of the user --check report tests.
func syncedUserSkillAndRules(t *testing.T) (home, source string) {
	t.Helper()
	home, source = userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule one.\n")
	writeFile(t, filepath.Join(source, "skills", "mine", "SKILL.md"), "---\nname: mine\ndescription: My skill\n---\nDo it.\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	return home, source
}

// The user --check report joined every path on one line with the state
// file, and named no command to run.
func TestSyncUserCheck_ListsOneDriftedFilePerLineByReason(t *testing.T) {
	home, source := syncedUserSkillAndRules(t)
	if err := os.Remove(filepath.Join(home, ".claude", "skills", "mine", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "# Agreements\n\n- Rule two.\n")

	out, warnings, err := runUserAgentTest("--only", "claude", "--check")
	if err == nil {
		t.Fatalf("--check passed on drift:\n%s", out)
	}
	want := "✗ user configuration: drift\n" +
		"    1 file missing (run `agnostic-ai sync --scope user --only claude` to create):\n" +
		"      - ~/.claude/skills/mine/SKILL.md\n" +
		"    1 file out of date (run `agnostic-ai sync --scope user --only claude` to update):\n" +
		"      - ~/.claude/CLAUDE.md\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(warnings, "to reconcile, run: agnostic-ai sync --scope user --only claude\n") {
		t.Errorf("stderr names no reconcile command:\n%s", warnings)
	}
	if got := err.Error(); got != "user configuration drift: 2 files" {
		t.Errorf("error = %q", got)
	}
	for _, s := range []string{out, warnings, err.Error()} {
		if strings.Contains(s, "state/global.json") {
			t.Errorf("the state file is listed as drift:\n%s", s)
		}
	}
}

func TestSyncUserCheck_GroupsHandEditsApart(t *testing.T) {
	home, _ := syncedUserSkillAndRules(t)
	editUserFile(t, filepath.Join(home, ".claude", "skills", "mine", "SKILL.md"), "Do it.", "Do it by hand.")

	out, _, err := runUserAgentTest("--only", "claude", "--check")
	if err == nil {
		t.Fatalf("--check passed on a hand edit:\n%s", out)
	}
	want := "✗ user configuration: drift\n" +
		"    1 file edited since the last user-level sync (move the edit into ~/source, or sync with --backup to keep a .bak copy):\n" +
		"      - ~/.claude/skills/mine/SKILL.md\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
}
