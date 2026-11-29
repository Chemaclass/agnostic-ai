//go:build unix

package mcpprobe

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
)

func headersCommand(ctx context.Context, helper string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", helper)
}

func startProcess(_ context.Context, cmd *exec.Cmd) (func() error, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var once sync.Once
	var stopErr error
	stop := func() error {
		once.Do(func() {
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Process.Kill()
			if err != nil && !errors.Is(err, syscall.ESRCH) {
				stopErr = fmt.Errorf("terminate MCP process group: %w", err)
			}
		})
		return stopErr
	}
	cmd.Cancel = stop
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return stop, nil
}

// stopFailed reports whether a cleanup error means a process may still
// run. Call it once the leader was reaped. macOS answers EPERM, not
// ESRCH, to a signal for a group that holds only an exited leader, so a
// refused signal is checked again by asking whether the group exists.
func stopFailed(err error, pid int) bool {
	return cleanupFailed(err, func() error { return syscall.Kill(-pid, 0) })
}

// cleanupFailed decides for stopFailed. probeGroup sends signal 0 to the
// process group: only ESRCH says the group is gone. No error means it
// still exists, and any other answer leaves that unknown, so both keep
// the refused signal as a failure.
func cleanupFailed(err error, probeGroup func() error) bool {
	if err == nil {
		return false
	}
	if !errors.Is(err, syscall.EPERM) {
		return true
	}
	return !errors.Is(probeGroup(), syscall.ESRCH)
}
