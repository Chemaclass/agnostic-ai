//go:build unix

package conversations

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

func startConversationProcess(_ context.Context, cmd *exec.Cmd) (func() error, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// On macOS a group kill alone can miss the leader.
		_ = cmd.Process.Kill()
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() error {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return nil
	}, nil
}
