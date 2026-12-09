//go:build !unix && !windows

package ownedprocess

import (
	"context"
	"os/exec"
)

func start(_ context.Context, cmd *exec.Cmd, _ bool) (*Tree, error) {
	tree := &Tree{}
	if cancel := cmd.Cancel; cancel != nil {
		cmd.Cancel = func() error {
			err := cancel()
			if err == nil {
				tree.canceled.Store(true)
			}
			return err
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return tree, nil
}
