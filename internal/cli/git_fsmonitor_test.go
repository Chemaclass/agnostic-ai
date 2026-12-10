package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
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
		name       string
		input      string
		dropLedger bool
		args       []string
	}{
		{"sync --check --json", "", false, []string{"sync", "--check", "--json"}},
		{"sync", "", false, []string{"sync"}},
		{"status", "", true, []string{"status"}},
		{"doctor", "", false, []string{"doctor"}},
		{"import reconcile", "", false, []string{"import", "reconcile", "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--map", ".claude/skills=.agnostic-ai/skills"}},
		{"hook guard stop", `{}`, true, []string{"hook", "guard", "stop"}},
	}
	for _, c := range commands {
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		writeFile(t, "CLAUDE.md", "edited by hand\n")
		writeAgnosticFile(t, "# Shared\n\nEdited.\n")
		if c.dropLedger {
			if err := os.Remove(ledger.StateFilePath(".")); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		out, _ := runRootWithInput(t, c.input, c.args...)
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("%s ran the repository's core.fsmonitor command\n%s", c.name, out)
		}
	}
}

func TestHistoryProofDoesNotRunTheRepositoryGPGProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake gpg program is a shell script")
	}
	dir, git := gitRepo(t)
	testutil.Chdir(t, dir)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	git("config", "gc.auto", "0")
	git("config", "maintenance.auto", "false")
	writeFile(t, filepath.Join(".claude", "x.json"), "{}\n")
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	gitOut := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	header, message, _ := strings.Cut(gitOut("", "cat-file", "commit", "HEAD"), "\n\n")
	signed := header + "\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n -----END PGP SIGNATURE-----\n\n" + message + "\n"
	git("update-ref", "HEAD", gitOut(signed, "hash-object", "-t", "commit", "-w", "--stdin"))

	marker := filepath.Join(t.TempDir(), "gpg-ran")
	program := filepath.Join(t.TempDir(), "gpg")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n: > '"+marker+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git("config", "gpg.program", program)
	git("config", "log.showSignature", "true")
	gitOut("", "log", "-1", "--format=%H")
	if _, err := os.Stat(marker); err != nil {
		t.Skipf("this Git does not verify signatures on log: %v", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	(&historyRenderer{}).proves(filepath.Join(".claude", "x.json"))

	if _, err := os.Stat(marker); err == nil {
		t.Error("the history proof ran the repository's gpg.program")
	}
}
