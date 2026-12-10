package mcpprobe

import (
	"context"
	"errors"
	"os/exec"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func headersCommand(ctx context.Context, helper string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(cmd.Path) + ` /d /s /c "` + helper + `"`}
	return cmd
}

func startProcess(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	tree, err := ownedprocess.Start(ctx, cmd)
	if failed, ok := errors.AsType[*ownedprocess.StartError](err); ok {
		return nil, WithCleanupError(failed.Err, failed.Cleanup)
	}
	if err != nil {
		return nil, err
	}
	return tree.Stop, nil
}

// stopFailed reports whether a cleanup error means a process may still run.
func stopFailed(err error, _ int) bool { return err != nil }
