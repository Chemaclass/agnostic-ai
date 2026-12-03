package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Under gitignore.commit, a project-local or personal spec never reaches
// a committed file, so a sync leaves git status clean.
func TestSync_LocalLayersLeaveCommittedOutputsAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	bin := builtBinary(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Join(home, ".agnostic-ai"))

	run := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, ".agnostic-ai", "rules"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex]\ngitignore:\n  enabled: true\n  commit: [cloud]\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), []byte("---\nname: style\ndescription: Style.\n---\nKeep it short.\n"), 0o644))
	git(t, dir, "init", "-q")
	run(t, dir, "sync")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "init")

	must(t, os.MkdirAll(filepath.Join(dir, ".agnostic-ai", "local", "rules"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, ".agnostic-ai", "local", "rules", "probe.md"), []byte("---\nname: probe\ndescription: Probe.\n---\nPRIVATE PROBE TEXT.\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(home, ".agnostic-ai", "local"), 0o755))
	must(t, os.WriteFile(filepath.Join(home, ".agnostic-ai", "local", "AGNOSTIC_AI.md"), []byte("PERSONAL TEXT.\n"), 0o644))

	out := run(t, dir, "sync")
	if strings.Contains(out, "to commit") {
		t.Errorf("sync asks to commit a file:\n%s", out)
	}
	if !strings.Contains(out, ".agnostic-ai/local/rules/probe.md") {
		t.Errorf("sync does not name the local spec it keeps out:\n%s", out)
	}
	if status := git(t, dir, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Fatalf("git status is not clean:\n%s", status)
	}
	grep := exec.Command("git", "grep", "-l", "-e", "PRIVATE PROBE", "-e", "PERSONAL TEXT")
	grep.Dir = dir
	if hits, err := grep.Output(); err == nil {
		t.Errorf("tracked files hold local text:\n%s", hits)
	}
	run(t, dir, "sync", "--check")
}
