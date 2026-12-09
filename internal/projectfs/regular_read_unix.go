//go:build unix

package projectfs

import "syscall"

// openNoWait makes opening a pipe return at once instead of waiting for
// a writer.
const openNoWait = syscall.O_NONBLOCK
