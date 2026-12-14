package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A checkout with Windows line endings holds the committed ignore files in
// CRLF; a sync that has nothing to change leaves them as they are.
func TestSync_KeepsCRLFIgnoreFilesClean(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	bin := builtBinary(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Join(home, ".agnostic-ai"))

	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	must(t, os.MkdirAll(filepath.Join(dir, ".agnostic-ai", "rules"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex]\nbuiltins: []\ngitignore:\n  enabled: true\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".agnostic-ai", "rules", "style.md"), []byte("---\nname: style\ndescription: Code style\n---\nUse clear names.\n"), 0o644))
	git("init", "-q")
	git("config", "core.autocrlf", "false")
	run("sync")
	git("add", "-A")
	git("commit", "-qm", "fixture")

	git("config", "core.autocrlf", "true")
	files := []string{".gitignore", ".worktreeinclude"}
	written := map[string]string{}
	for _, name := range files {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		written[name] = strings.ReplaceAll(string(data), "\n", "\r\n")
		must(t, os.Remove(path))
	}
	git(append([]string{"checkout", "--"}, files...)...)
	for _, name := range files {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != written[name] {
			t.Fatalf("checkout did not write %s in CRLF: %q", name, got)
		}
	}

	run("sync", "--keep-edits", "--quiet")

	if status := git("status", "--porcelain"); status != "" {
		t.Errorf("sync left changes:\n%s", status)
	}
	for _, name := range files {
		if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != written[name] {
			t.Errorf("%s changed:\ngot  %q\nwant %q", name, got, written[name])
		}
	}

	// Earlier versions rewrote the block in LF and left a line holding a
	// lone CR after it.
	ignore := filepath.Join(dir, ".gitignore")
	if !strings.HasPrefix(written[".gitignore"], "# >>> agnostic-ai (managed) >>>") {
		t.Fatalf("fixture .gitignore holds more than the block: %q", written[".gitignore"])
	}
	must(t, os.WriteFile(ignore, []byte(strings.ReplaceAll(written[".gitignore"], "\r\n", "\n")+"\r\n"), 0o644))

	run("sync", "--keep-edits", "--quiet")

	if got, _ := os.ReadFile(ignore); string(got) != written[".gitignore"] {
		t.Errorf("damaged .gitignore not repaired:\ngot  %q\nwant %q", got, written[".gitignore"])
	}
	if status := git("status", "--porcelain"); status != "" {
		t.Errorf("sync left changes after the repair:\n%s", status)
	}
}
