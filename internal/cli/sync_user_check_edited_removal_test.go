package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A hand-edited file whose spec was removed was listed as "run sync to
// remove it", but plain sync stops on the hand edit.
func TestSyncUserCheck_EditedFilePendingRemovalSaysHowToKeepTheEdit(t *testing.T) {
	home, source := syncedUserSkillAndRules(t)
	skill := filepath.Join(home, ".claude", "skills", "mine", "SKILL.md")
	editUserFile(t, skill, "Do it.", "Do it by hand.")
	if err := os.RemoveAll(filepath.Join(source, "skills", "mine")); err != nil {
		t.Fatal(err)
	}

	out, warnings, err := runUserAgentTest("--only", "claude", "--check")
	if err == nil {
		t.Fatalf("--check passed:\n%s", out)
	}
	want := "✗ user configuration: drift\n" +
		"    1 file edited since the last user-level sync, pending removal (move the edit into ~/source to keep it, or sync with --backup to remove it and keep a .bak copy):\n" +
		"      - ~/.claude/skills/mine/SKILL.md\n"
	if out != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, want)
	}
	if strings.Contains(warnings, "to reconcile, run:") {
		t.Errorf("stderr suggests a plain sync, which stops on the edit:\n%s", warnings)
	}

	out, _, err = runUserAgentTest("--only", "claude", "--check", "--format", "github")
	if err == nil {
		t.Fatalf("--check --format github passed:\n%s", out)
	}
	p := filepath.ToSlash(skill)
	wantGitHub := "::error file=" + githubProp(p) + "::" + p + " was edited since the last user-level sync and is no longer generated; move the edit into " + filepath.ToSlash(source) +
		" to keep it, or run agnostic-ai sync --scope user --only claude --backup to remove it and keep a .bak copy\n"
	if out != wantGitHub {
		t.Errorf("stdout:\n%s\nwant:\n%s", out, wantGitHub)
	}

	// The advice holds: --backup removes the file and keeps the edit.
	if _, _, err := runUserAgentTest("--only", "claude", "--backup"); err != nil {
		t.Fatalf("sync --backup: %v", err)
	}
	if _, err := os.Lstat(skill); !os.IsNotExist(err) {
		t.Errorf("sync --backup left %s, stat err %v", skill, err)
	}
	if data, err := os.ReadFile(skill + ".bak"); err != nil || !strings.Contains(string(data), "Do it by hand.") {
		t.Errorf("sync --backup kept no .bak with the edit: %v\n%s", err, data)
	}
}
