//go:build unix

package mcpprobe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A server that exits before it replies is one plain failure. macOS
// refuses to signal its emptied process group, which used to add a
// second line, "terminate MCP process group: operation not permitted".
func TestListTools_StdioServerThatExitsEarlyReportsOneLine(t *testing.T) {
	path, err := exec.LookPath("false")
	if err != nil {
		t.Skip("no false command")
	}
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = ListTools(c, Server{Command: path}, "test")
	if err == nil {
		t.Fatal("a server that exits at once listed its tools")
	}
	if text := err.Error(); strings.Contains(text, "\n") || strings.Contains(text, "terminate MCP process group") || !strings.Contains(text, "before replying") {
		t.Errorf("error = %q, want one line naming the missing reply", text)
	}
}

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
func TestWithCleanupError_StaysOnOneLine(t *testing.T) {
	probe, cleanup := errors.New("no reply"), errors.New("terminate MCP process group: boom")
	joined := withCleanupError(probe, cleanup)
	if joined.Error() != "no reply; terminate MCP process group: boom" || !errors.Is(joined, probe) || !errors.Is(joined, cleanup) {
		t.Errorf("joined = %q", joined)
	}
	if withCleanupError(probe, nil).Error() != "no reply" || withCleanupError(nil, cleanup).Error() != cleanup.Error() || withCleanupError(nil, nil) != nil {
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
