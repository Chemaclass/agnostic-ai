package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestCommandsDoNotRunTheRepositoryFSMonitor(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := testutil.TempCwd(t)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("AGNOSTIC_AI_TARGET", "claude")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	for _, kv := range [][2]string{{"core.autocrlf", "false"}, {"gc.auto", "0"}, {"maintenance.auto", "false"}} {
		git("config", kv[0], kv[1])
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeAgnosticFile(t, "# Shared\n")
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "base")

	marker := filepath.Join(t.TempDir(), "fsmonitor-ran")
	git("config", "core.fsmonitor", "touch '"+filepath.ToSlash(marker)+"'; true")
	git("status", "--porcelain")
	if _, err := os.Stat(marker); err != nil {
		t.Skipf("this Git does not run core.fsmonitor commands: %v", err)
	}

	commands := []struct {
		name  string
		input string
		args  []string
	}{
		{"sync --check --json", "", []string{"sync", "--check", "--json"}},
		{"sync", "", []string{"sync"}},
		{"status", "", []string{"status"}},
		{"doctor", "", []string{"doctor"}},
		{"import", "", []string{"import", "claude"}},
		{"hook guard stop", `{}`, []string{"hook", "guard", "stop"}},
	}
	for _, c := range commands {
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		writeFile(t, "CLAUDE.md", "edited by hand\n")
		writeAgnosticFile(t, "# Shared\n\nEdited.\n")
		out, _ := runRootWithInput(t, c.input, c.args...)
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("%s ran the repository's core.fsmonitor command\n%s", c.name, out)
		}
	}
}
