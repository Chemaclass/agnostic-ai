//go:build !windows

package cli

import "syscall"

var errMkdirNameTaken error = syscall.EEXIST
