//go:build !windows

// The stub git below is a shell script, which Windows cannot run.

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

// blockingGit puts a git first on PATH that runs the real one, except
// for a call whose arguments hold block: that one writes its process id
// to the returned file and sleeps.
func blockingGit(t *testing.T, block string) (ready string) {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	bin := t.TempDir()
	ready = filepath.Join(bin, "ready")
	script := "#!/bin/sh\ncase \" $* \" in\n*" + adapters.ShellQuote(" "+block+" ") + "*)\n\techo $$ > " + adapters.ShellQuote(ready) + "\n\texec sleep 30 ;;\nesac\nexec " + adapters.ShellQuote(gitPath) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return ready
}

func waitForBlockedGit(t *testing.T, ready string, done <-chan error) int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("the command ended before its git call blocked: %v", err)
		default:
		}
		if data, err := os.ReadFile(ready); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the git call never started")
	return 0
}

func TestExecute_CancelStopsABlockedGitCall(t *testing.T) {
	cases := []struct {
		name, block, stdin string
		args               func(dir string) []string
	}{
		{
			name:  "install-hook",
			block: "rev-parse --show-toplevel",
			args:  func(string) []string { return []string{"install-hook"} },
		},
		{
			name:  "import reconcile",
			block: "--verify",
			args: func(string) []string {
				return []string{"import", "reconcile", "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--map", ".cursor/skills=.agnostic-ai/skills"}
			},
		},
		{
			name:  "hook worktree-remove",
			block: "worktree list",
			args: func(dir string) []string {
				return []string{"hook", "worktree-remove", "--repo", dir, "--allowed-root", dir}
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			chdir(t, dir)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
			ready := blockingGit(t, c.block)
			root := NewRootCmd("test")
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			payload := `{"hook_event_name":"WorktreeRemove","worktree_path":"` + filepath.Join(dir, "gone") + `"}`
			root.SetIn(strings.NewReader(payload))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := Execute(ctx, root, c.args(dir))
				done <- err
			}()

			pid := waitForBlockedGit(t, ready, done)
			cancel()

			select {
			case err := <-done:
				var interrupted interface{ ExitCode() int }
				if !errors.As(err, &interrupted) || err.Error() != "interrupted" || interrupted.ExitCode() != 130 {
					t.Fatalf("err = %v, want interrupted with exit status 130; output:\n%s", err, &out)
				}
			case <-time.After(time.Second):
				t.Fatal("the command did not return within a second of the cancel")
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Errorf("the blocked git %d still runs: %v", pid, err)
			}
		})
	}
}
