//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// highestShellPID is the largest pid the system gives a process. macOS ps
// fails the whole read when one pid is above it.
func highestShellPID() int {
	if runtime.GOOS == "darwin" {
		return 99999
	}
	return 1 << 22
}

// readProcessStarts asks ps for the start time of each of pids that runs,
// in UTC and the C locale, the way the chat's shells name it.
func readProcessStarts(pids []int) (map[int]string, error) {
	ids := make([]string, len(pids))
	for i, pid := range pids {
		ids[i] = strconv.Itoa(pid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,lstart=", "-p", strings.Join(ids, ","))
	cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
	out, err := cmd.Output()
	// ps exits 1 with nothing on stderr when some or all pids do not run.
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1 || strings.TrimSpace(string(exit.Stderr)) != "") {
		return nil, err
	}
	return psStartsOf(string(out)), nil
}
