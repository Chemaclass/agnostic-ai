package companionapp

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// machineArch is the Mac's own processor. An Intel agnostic-ai under
// Rosetta still installs the Apple silicon companion.
func machineArch() string {
	if translated, err := unix.SysctlUint32("sysctl.proc_translated"); err == nil && translated == 1 {
		return "arm64"
	}
	return runtime.GOARCH
}
