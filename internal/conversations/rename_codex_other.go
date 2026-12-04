//go:build !unix && !windows

package conversations

import (
	"context"
	"os/exec"
)

func startConversationProcess(_ context.Context, cmd *exec.Cmd) (func() error, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() error { return nil }, nil
}
