//go:build !unix && !windows

package conversations

import (
	"context"
	"os/exec"

	"github.com/chemaclass/agnostic-ai/internal/ownedprocess"
)

func startConversationProcess(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	tree, err := ownedprocess.Start(ctx, cmd)
	if err != nil {
		return nil, err
	}
	return tree.Stop, nil
}
