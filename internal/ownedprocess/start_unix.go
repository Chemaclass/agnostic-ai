//go:build unix

package ownedprocess

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func start(_ context.Context, cmd *exec.Cmd, keepNaturalExit bool) (*Tree, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid, cmd.SysProcAttr.Pgid = true, 0
	tree := &Tree{}
	signalGroup := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var once sync.Once
	var groupErr error
	stop := func(canceled bool) error {
		once.Do(func() {
			// On macOS a group signal alone can miss the leader.
			if err := cmd.Process.Kill(); canceled && err == nil {
				tree.canceled.Store(true)
			}
			groupErr = signalGroup()
		})
		if canceled && keepNaturalExit && errors.Is(groupErr, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return groupSignalError(groupErr)
	}
	tree.stop = func() error { return stop(false) }
	tree.reap = sync.OnceValue(func() error { return groupSignalError(signalGroup()) })
	if cmd.Cancel != nil {
		cmd.Cancel = func() error { return stop(true) }
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return tree, nil
}

func groupSignalError(err error) error {
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return fmt.Errorf("terminate process group: %w", err)
}

// WaitGroup waits for the remaining live members of a stopped process group.
func WaitGroup(group int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		out, err := exec.CommandContext(ctx, "ps", "-axo", "pgid=,stat=").Output()
		if err != nil {
			return fmt.Errorf("check process group %d: %w", group, err)
		}
		alive := false
		for line := range strings.SplitSeq(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			pid, err := strconv.Atoi(fields[0])
			if err == nil && pid == group && !strings.HasPrefix(fields[1], "Z") {
				alive = true
				break
			}
		}
		if !alive {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("process group %d did not stop: %w", group, ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// GroupStopFailed checks a refused signal again after the group leader is reaped.
func GroupStopFailed(err error, group int) bool {
	return groupStopFailed(err, func() error { return syscall.Kill(-group, 0) })
}

func groupStopFailed(err error, probeGroup func() error) bool {
	if !errors.Is(err, syscall.EPERM) {
		return err != nil
	}
	return !errors.Is(probeGroup(), syscall.ESRCH)
}
