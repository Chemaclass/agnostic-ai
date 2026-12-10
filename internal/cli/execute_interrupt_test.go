//go:build !windows

// The stub git below is a shell script, which Windows cannot run.

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
// to the returned file and sleeps. When fail is set, a call whose
// arguments hold it exits 128, and only calls after that one block.
func blockingGit(t *testing.T, block, fail string) (ready string) {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	bin := t.TempDir()
	ready = filepath.Join(bin, "ready")
	failed := filepath.Join(bin, "failed")
	failing, blocking := "", "*"+adapters.ShellQuote(" "+block+" ")+"*)"
	if fail != "" {
		failing = "*" + adapters.ShellQuote(" "+fail+" ") + "*)\n\t: > " + adapters.ShellQuote(failed) + "\n\techo 'fatal: stub failure' >&2\n\texit 128 ;;\n"
		blocking += "\n\ttest -e " + adapters.ShellQuote(failed) + " || exec " + adapters.ShellQuote(gitPath) + " \"$@\""
	}
	blocking += "\n"
	script := "#!/bin/sh\ncase \" $* \" in\n" + failing + blocking + "\techo $$ > " + adapters.ShellQuote(ready) + "\n\texec sleep 30 ;;\nesac\nexec " + adapters.ShellQuote(gitPath) + " \"$@\"\n"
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
		name, block, fail string
		args              func(dir string) []string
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
			name:  "import reconcile layout check",
			fail:  "--verify",
			block: "--git-common-dir --show-prefix",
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
			ready := blockingGit(t, c.block, c.fail)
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

const signalHelperEnv = "AGNOSTIC_AI_TEST_SIGNAL_HELPER"

// readMarker writes a file on the first read, so a test knows the
// command waits on its input.
type readMarker struct {
	path   string
	r      io.Reader
	marked bool
}

func (m *readMarker) Read(p []byte) (int, error) {
	if !m.marked {
		m.marked = true
		if err := os.WriteFile(m.path, nil, 0o600); err != nil {
			return 0, err
		}
	}
	return m.r.Read(p)
}

// TestSignalHelperProcess runs the CLI the way main does, with the
// signal context, so a test can send it real signals.
func TestSignalHelperProcess(t *testing.T) {
	raw := os.Getenv(signalHelperEnv)
	if raw == "" {
		t.Skip("helper process")
	}
	var run struct {
		Marker string
		Args   []string
	}
	if err := json.Unmarshal([]byte(raw), &run); err != nil {
		t.Fatal(err)
	}
	ctx, stop := SignalContext(context.Background())
	defer stop()
	root := NewRootCmd("test")
	root.SetIn(&readMarker{path: run.Marker, r: os.Stdin})
	if _, err := Execute(ctx, root, run.Args); err != nil {
		t.Fatal(err)
	}
}

// A hook runner that sends one SIGTERM while the payload has not come
// must end the command: nothing reads the context while it waits.
func TestHookWorktreeRemove_FirstSIGTERMEndsAWaitForThePayload(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "reading")
	raw, err := json.Marshal(map[string]any{"Marker": marker, "Args": []string{"hook", "worktree-remove", "--repo", dir, "--allowed-root", dir}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSignalHelperProcess$")
	cmd.Env = append(os.Environ(), signalHelperEnv+"="+string(raw))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the command ended before it read its input: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("the command never read its input")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("wait = %v, want the process ended by SIGTERM", err)
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
			t.Fatalf("wait = %v, want the process ended by SIGTERM", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the first SIGTERM did not end a command waiting for its payload")
	}
}

// A setup the cancel stopped must still report a completion marker it
// could not remove: the next run would read it as a finished setup.
func TestHookWorktreeRefresh_CancelKeepsAFailedMarkerCleanup(t *testing.T) {
	main, linked, _, marker := refreshFixture(t, false)
	ready := filepath.Join(t.TempDir(), "ready")
	t.Setenv("AGNOSTIC_REFRESH_MARKER", marker)
	t.Setenv("AGNOSTIC_REFRESH_READY", ready)
	writeFile(t, filepath.Join(linked, ".agnostic-ai", "environments", "dev.yaml"), "name: dev\nsetup: |\n  mkdir -p \"$AGNOSTIC_REFRESH_MARKER/kept\"\n  : > \"$AGNOSTIC_REFRESH_READY\"\n  exec sleep 30\n")
	if out, err := runCLI(t, "sync", "--quiet"); err != nil {
		t.Fatalf("sync setup: %v\n%s", err, out)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	root := NewRootCmd("test")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	done := make(chan error, 1)
	go func() {
		_, err := Execute(ctx, root, []string{"hook", "worktree-refresh", "--repo", main, "--worktree", linked})
		done <- err
	}()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("refresh ended before its setup started: %v\n%s", err, &out)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the setup never started")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()

	select {
	case err := <-done:
		var interrupted interface{ ExitCode() int }
		if err == nil || !strings.HasPrefix(err.Error(), "interrupted: claude worktree setup") || !strings.Contains(err.Error(), "remove "+marker) || !errors.As(err, &interrupted) || interrupted.ExitCode() != 130 {
			t.Fatalf("err = %v, want interrupted with the failed marker removal, exit status 130", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the canceled refresh did not return")
	}
}

// gitStub puts a git first on PATH whose cases run before the real git,
// which the script can call as "$real". It returns the stub's folder.
func gitStub(t *testing.T, cases string) (bin string) {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	bin = t.TempDir()
	script := "#!/bin/sh\nreal=" + adapters.ShellQuote(gitPath) + "\nstub=" + adapters.ShellQuote(bin) + "\ncase \" $* \" in\n" + cases + "esac\nexec \"$real\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

func waitUntil(t *testing.T, what string, done <-chan error, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		select {
		case err := <-done:
			t.Fatalf("the command ended before %s: %v", what, err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHookWorktreeRemove_CancelDuringTheRemovalKeepsItsSuccess(t *testing.T) {
	main, allowed, linked := disposableWorktree(t)
	bin := gitStub(t, "*' worktree remove '*)\n\t: > \"$stub/started\"\n\twhile ! test -e \"$stub/resume\"; do sleep 0.02; done ;;\n")
	resume := filepath.Join(bin, "resume")
	defer func() { _ = os.WriteFile(resume, nil, 0o600) }()
	root := NewRootCmd("test")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(`{"hook_event_name":"WorktreeRemove","worktree_path":"` + linked + `"}`))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Execute(ctx, root, []string{"hook", "worktree-remove", "--repo", main, "--allowed-root", allowed})
		done <- err
	}()
	waitUntil(t, "the removal started", done, func() bool { return exists(filepath.Join(bin, "started")) })

	cancel()
	if err := os.WriteFile(resume, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("err = %v, want success for a removal that finished\n%s", err, &out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the removal did not return")
	}
	if !strings.Contains(out.String(), "removed: "+linked) || strings.Contains(out.String(), "interrupted") {
		t.Errorf("output = %q, want the removal reported and no interrupt", &out)
	}
	if _, err := os.Stat(linked); !os.IsNotExist(err) {
		t.Errorf("the worktree remains: %v", err)
	}
}

// The cancel lands after the last git call of the planning section
// returned: the call's process is gone, and a child it left holds its
// output open until resume exists.
func TestImportReconcile_CancelAsPlanningEndsStopsTheRun(t *testing.T) {
	dir := setupGitRepo(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	chdir(t, dir)
	bin := gitStub(t, "*' ls-tree '*':(literal).agnostic-ai/skills '*)\n\tn=$(cat \"$stub/count\" 2>/dev/null || echo 0)\n\tn=$((n + 1))\n\techo $n > \"$stub/count\"\n\tif [ \"$n\" = 2 ]; then\n\t\t\"$real\" \"$@\"\n\t\tstatus=$?\n\t\t(while ! test -e \"$stub/resume\"; do sleep 0.02; done) &\n\t\techo $$ > \"$stub/pid\"\n\t\texit $status\n\tfi ;;\n")
	resume := filepath.Join(bin, "resume")
	defer func() { _ = os.WriteFile(resume, nil, 0o600) }()
	root := NewRootCmd("test")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Execute(ctx, root, []string{"import", "reconcile", "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--map", ".cursor/skills=.agnostic-ai/skills"})
		done <- err
	}()
	pid := 0
	waitUntil(t, "the last tree read ended", done, func() bool {
		if pid == 0 {
			data, err := os.ReadFile(filepath.Join(bin, "pid"))
			if err != nil {
				return false
			}
			if pid, err = strconv.Atoi(strings.TrimSpace(string(data))); err != nil {
				return false
			}
		}
		return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
	})

	cancel()
	if err := os.WriteFile(resume, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		var interrupted interface{ ExitCode() int }
		if err == nil || err.Error() != "interrupted" || !errors.As(err, &interrupted) || interrupted.ExitCode() != 130 {
			t.Fatalf("err = %v, want interrupted with exit status 130\n%s", err, &out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("reconcile did not return")
	}
}
