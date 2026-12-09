//go:build unix

package cli

import (
	"context"
	"errors"
	"os/exec"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func runOwnedCommand(ctx context.Context, cmd *exec.Cmd) error {
	tree, err := ownedprocess.Start(ctx, cmd)
	if err != nil {
		return err
	}
	if err := cmd.Wait(); err != nil {
		return errors.Join(err, tree.Reap(), ownedprocess.WaitGroup(cmd.Process.Pid))
	}
	return tree.Release()
}
