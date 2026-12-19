//go:build !windows

package hookrun

import "os/exec"

func rawCmdLine(*exec.Cmd, []string) {}
