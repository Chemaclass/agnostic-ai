//go:build unix

package mcpprobe

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// A refused group signal is dropped only when the group is gone. A
// group that still exists, or one whose state is unknown, may hold a
// descendant that was not stopped.
func TestCleanupFailed_DropsARefusedSignalOnlyWhenTheGroupIsGone(t *testing.T) {
	refused := &os.SyscallError{Syscall: "kill", Err: syscall.EPERM}
	for name, tc := range map[string]struct {
		err, probe error
		want       bool
	}{
		"no error":                   {nil, nil, false},
		"another error, group gone":  {errors.New("boom"), syscall.ESRCH, true},
		"refused, group gone":        {refused, syscall.ESRCH, false},
		"refused, group exists":      {refused, nil, true},
		"refused, probe refused":     {refused, syscall.EPERM, true},
		"refused, probe unclear":     {refused, syscall.EINVAL, true},
		"refused, wrapped gone":      {refused, &os.SyscallError{Syscall: "kill", Err: syscall.ESRCH}, false},
		"wrapped refusal, no answer": {fmt.Errorf("terminate MCP process group: %w", syscall.EPERM), errors.New("unknown"), true},
	} {
		if got := cleanupFailed(tc.err, func() error { return tc.probe }); got != tc.want {
			t.Errorf("%s: cleanupFailed = %v, want %v", name, got, tc.want)
		}
	}
}

// A live group answers signal 0, so its refused cleanup stays reported.
func TestStopFailed_KeepsARefusedSignalWhileTheGroupExists(t *testing.T) {
	refused := &os.SyscallError{Syscall: "kill", Err: syscall.EPERM}
	live := exec.Command("sleep", "30")
	live.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := live.Start(); err != nil {
		t.Skip("no sleep command")
	}
	pid := live.Process.Pid
	if !stopFailed(refused, pid) {
		t.Error("a refused signal was dropped while the group still runs")
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = live.Wait()
	if stopFailed(refused, pid) {
		t.Error("a refused signal was kept after the group was reaped")
	}
}

// A cleanup failure joins the probe error on its line.
func TestWithCleanupError_StaysOnOneLineAndSplits(t *testing.T) {
	probe, cleanup := errors.New("no reply"), errors.New("terminate MCP process group: boom")
	joined := WithCleanupError(probe, cleanup)
	var found *CleanupError
	if joined.Error() != "no reply; terminate MCP process group: boom" || !errors.Is(joined, probe) || !errors.Is(joined, cleanup) || !errors.As(joined, &found) || found.Error() != cleanup.Error() {
		t.Errorf("joined = %q, cleanup part = %v", joined, found)
	}
	if first, second := SplitCleanup(fmt.Errorf("start: %w", joined)); !errors.Is(first, probe) || errors.Is(first, cleanup) || second == nil || !errors.Is(second, cleanup) {
		t.Errorf("split = %v and %v, want the probe error apart from the cleanup error", first, second)
	}
	if first, second := SplitCleanup(WithCleanupError(nil, cleanup)); first != nil || second == nil {
		t.Errorf("split of a lone cleanup error = %v and %v", first, second)
	}
	if first, second := SplitCleanup(probe); !errors.Is(first, probe) || second != nil {
		t.Errorf("split of a lone probe error = %v and %v", first, second)
	}
	if WithCleanupError(probe, nil).Error() != "no reply" || WithCleanupError(nil, cleanup).Error() != cleanup.Error() || WithCleanupError(nil, nil) != nil {
		t.Error("a missing side changed the other")
	}
}

func processRunning(t *testing.T, pid int) bool {
	t.Helper()
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "stat=").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false
		}
		t.Fatalf("check owned descendant: %v", err)
	}
	state := strings.TrimSpace(string(out))
	return state != "" && !strings.HasPrefix(state, "Z")
}
