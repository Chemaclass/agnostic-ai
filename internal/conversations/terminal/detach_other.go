//go:build !darwin && !linux

package terminal

import (
	"os/exec"
)

// detach has no session to start here.
func detach(*exec.Cmd) {}
