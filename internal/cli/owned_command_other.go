//go:build !unix && !windows

package cli

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
)

func runOwnedCommand(context.Context, *exec.Cmd) error {
	return fmt.Errorf("owned subprocesses are unsupported on %s", runtime.GOOS)
}
