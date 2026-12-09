//go:build unix

package mcpprobe

import (
	"context"
	"os/exec"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func headersCommand(ctx context.Context, helper string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", helper)
}

func startProcess(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	tree, err := ownedprocess.Start(ctx, cmd)
	if err != nil {
		return nil, err
	}
	return tree.Stop, nil
}

func stopFailed(err error, pid int) bool { return ownedprocess.GroupStopFailed(err, pid) }
