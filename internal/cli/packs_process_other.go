//go:build !unix && !windows

package cli

import (
	"context"
	"os/exec"
)

func runPackProcess(_ context.Context, cmd *exec.Cmd) error {
	return cmd.Run()
}
