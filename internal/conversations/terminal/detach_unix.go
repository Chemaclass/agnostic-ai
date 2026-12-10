//go:build darwin || linux

package terminal

import (
	"os/exec"
	"syscall"
)

// detach starts cmd in a session of its own, apart from this process's
// terminal and its signals.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
