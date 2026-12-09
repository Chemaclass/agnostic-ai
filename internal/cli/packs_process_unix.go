//go:build unix

package cli

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func runPackProcess(ctx context.Context, cmd *exec.Cmd) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err == nil {
		_ = tty.Close()
		// Git stays in the shell's job group so terminal signals reach the whole job.
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = time.Second
		return cmd.Run()
	}

	if _, err := ownedprocess.Start(ctx, cmd, ownedprocess.KeepNaturalExit); err != nil {
		return err
	}
	return cmd.Wait()
}
