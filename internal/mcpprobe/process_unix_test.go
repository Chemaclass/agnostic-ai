//go:build unix

package mcpprobe

import (
	"context"
	"errors"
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

// Only a leader that exited by itself excuses a refused group signal.
func TestStopFailed_KeepsARefusedSignalForALeaderItHadToKill(t *testing.T) {
	refused := &os.SyscallError{Syscall: "kill", Err: syscall.EPERM}
	exited := exec.Command("false")
	_ = exited.Run()
	killed := exec.Command("sleep", "30")
	if err := killed.Start(); err != nil {
		t.Skip("no sleep command")
	}
	_ = killed.Process.Kill()
	_ = killed.Wait()
	if exited.ProcessState == nil {
		t.Skip("no false command")
	}
	for name, tc := range map[string]struct {
		err   error
		state *os.ProcessState
		want  bool
	}{
		"no error":               {nil, exited.ProcessState, false},
		"refused, leader exited": {refused, exited.ProcessState, false},
		"refused, leader killed": {refused, killed.ProcessState, true},
		"refused, state unknown": {refused, nil, true},
		"another error, exited":  {errors.New("boom"), exited.ProcessState, true},
	} {
		if got := stopFailed(tc.err, tc.state); got != tc.want {
			t.Errorf("%s: stopFailed = %v, want %v", name, got, tc.want)
		}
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
