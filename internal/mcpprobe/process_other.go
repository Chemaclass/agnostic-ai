//go:build !unix && !windows

package mcpprobe

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

func headersCommand(ctx context.Context, helper string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", helper)
}

func startProcess(context.Context, *exec.Cmd) (func() error, error) {
	return nil, fmt.Errorf("owned MCP processes are unsupported on %s", runtime.GOOS)
}

// stopFailed reports whether a cleanup error means a process may still run.
func stopFailed(err error, _ *os.ProcessState) bool { return err != nil }
