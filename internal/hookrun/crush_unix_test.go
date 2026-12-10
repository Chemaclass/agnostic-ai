//go:build unix

package hookrun

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A hook that signals its whole process group must not reach hook run:
// Crush starts every program in its own session.
func TestRunCrush_HookCannotSignalHookRunsProcessGroup(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntrap 'kill -TERM 0' EXIT\nexit 2\n"
	if err := os.WriteFile(filepath.Join(dir, "hooks", "guard.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The shell may exit 2 first, or die from its own SIGTERM, as dash
	// does. Crush reads that death as exit 1 for a ./ script it starts
	// through the shebang (dispatch.go:203-208) and as 128+15 for a
	// program it starts itself (exec_unix.go:95-99).
	for command, exits := range map[string][]int{"./hooks/guard.sh": {2, 1}, "hooks/guard.sh": {2, 128 + 15}} {
		r := RunCrush(command, dir, os.Environ(), nil, 5*time.Second, runtime.GOOS)
		if r.TimedOut || r.StartErr != nil || !slices.Contains(exits, r.Exit) {
			t.Errorf("%s: result = %+v, want exit in %v", command, r, exits)
		}
	}
}

// Crush interrupts a timed-out hook before it kills it, so a hook that
// traps INT and exits 2 still blocks.
func TestRunCrush_InterruptsBeforeKillingOnTimeout(t *testing.T) {
	// A script's background job inherits SIGINT ignored, so the hook's
	// trap would not fire; a Go handler makes children start with the default.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, syscall.SIGINT)
	t.Cleanup(func() { signal.Stop(interrupts) })
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The hook waits instead of spinning, so it does not compete for the
	// CPU it needs to run the trap in time.
	script := "#!/bin/sh\ntrap 'kill $! 2>/dev/null; printf \"interrupted\\n\"; exit 2' INT\nprintf 'ready\\n'\nsleep 30 >/dev/null 2>&1 &\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "hooks", "slow.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := RunCrush("hooks/slow.sh", dir, os.Environ(), nil, time.Second, runtime.GOOS)
	if r.TimedOut || r.Exit != 2 || DecideHandler("crush", "PreToolUse", Handler{}, r) != Block || r.Stdout != "ready\ninterrupted\n" {
		stage := "the runner did not return after the hook exited"
		switch r.Stdout {
		case "":
			stage = "the hook did not start before the deadline"
		case "ready\n":
			stage = "the hook did not handle SIGINT within the grace period"
		}
		t.Errorf("%s: result = %+v", stage, r)
	}
}

// hook run exits right after a run, so it must end every process the
// hook started, even one that ignores SIGINT.
func TestRunCrush_LeavesNoProcessBehind(t *testing.T) {
	if testing.Short() {
		t.Skip("waits on real processes")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntrap '' INT\nsleep 30 &\necho $! > child.pid\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "hooks", "stuck.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"hooks/stuck.sh", "./hooks/stuck.sh", `sh -c "trap '' INT; sleep 30 & echo \$! > child.pid; wait"`} {
		_ = os.Remove(filepath.Join(dir, "child.pid"))
		r := RunCrush(command, dir, os.Environ(), nil, time.Second, runtime.GOOS)
		if !r.TimedOut {
			t.Errorf("%s: result = %+v", command, r)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "child.pid"))
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); processRunning(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("%s: child %d survived the run: %v", command, pid, err)
		}
	}
}

// The interpreter does not wait for background jobs, so they are still
// running when the hook ends; none may outlive the run, even one that
// ignores the interrupt. The hook ends only once a job has recorded its
// pid: on a busy machine the first job can take longer to start than any
// fixed sleep.
func TestRunCrush_BackgroundJobsDoNotOutliveTheRun(t *testing.T) {
	dir := t.TempDir()
	stuck := `sh -c 'trap "" INT; echo $$ >> pids; exec sleep 30'`
	command := stuck + " & (sleep 0.2; " + stuck + ") & until [ -s pids ]; do sleep 0.02; done; sleep 0.1"
	RunCrush(command, dir, os.Environ(), nil, 5*time.Second, runtime.GOOS)
	time.Sleep(500 * time.Millisecond)
	raw, err := os.ReadFile(filepath.Join(dir, "pids"))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(raw)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); processRunning(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("process %d survived the run: %v", pid, err)
		}
	}
}

func TestCrushGroups_RefuseAProgramOnceReapBegan(t *testing.T) {
	var groups crushGroups
	groups.reap()
	cmd := exec.CommandContext(t.Context(), "true")
	if err := groups.start(cmd); !errors.Is(err, errCrushReaped) {
		t.Fatalf("start after reap = %v, want %v", err, errCrushReaped)
	}
	if cmd.Process != nil {
		t.Fatalf("start after reap ran the program as pid %d", cmd.Process.Pid)
	}
}

func TestGroupHasLiveMember_CountsZombiesAsGone(t *testing.T) {
	stats := func(lines ...string) func() ([]string, bool) {
		return func() ([]string, bool) { return lines, true }
	}
	for name, tc := range map[string]struct {
		stats func() ([]string, bool)
		want  bool
	}{
		"a running member":         {stats("41 (sleep) S 1 40 40 0", "40 (sh) Z 1 40 40 0"), true},
		"only zombies":             {stats("40 (sh) Z 1 40 40 0", "41 (sleep) Z 1 40 40 0"), false},
		"members of other groups":  {stats("50 (sleep) S 1 50 50 0"), false},
		"a comm with ) and spaces": {stats("41 (a) b (c)) R 1 40 40 0"), true},
		"no /proc":                 {func() ([]string, bool) { return nil, false }, true},
	} {
		if got := groupHasLiveMember(40, tc.stats); got != tc.want {
			t.Errorf("%s: groupHasLiveMember = %t, want %t", name, got, tc.want)
		}
	}
}

// processRunning reports whether pid has not exited; a zombie left for
// a missing init to reap has.
func processRunning(pid int) bool {
	if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		return false
	}
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return true
	}
	state, _, ok := parseProcStat(string(raw))
	return !ok || state != "Z"
}
