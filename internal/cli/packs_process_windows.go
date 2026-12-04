package cli

import (
	"context"
	"os/exec"
)

func runPackProcess(ctx context.Context, cmd *exec.Cmd) error {
	return runOwnedCommand(ctx, cmd)
}
