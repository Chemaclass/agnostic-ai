package ownedprocess

import (
	"errors"
	"os"
	"syscall"
)

// PIDAlive reports whether a process with pid runs.
func PIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}
