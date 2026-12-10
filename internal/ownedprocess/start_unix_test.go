//go:build unix

package ownedprocess

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestTree_StopEndsAnOwnedGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & printf 'ready\\n'; wait")
	cmd.WaitDelay = time.Second
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Start(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = tree.Stop()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	ready := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(output).ReadString('\n')
		if err == nil && line != "ready\n" {
			err = fmt.Errorf("unexpected readiness signal %q", line)
		}
		ready <- err
	}()
	select {
	case err := <-ready:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatalf("wait for readiness: %v", ctx.Err())
	}

	if err := tree.Stop(); err != nil {
		t.Errorf("stop group: %v", err)
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) {
		t.Errorf("wait for stopped leader = %v, want an exit error", err)
	}
	if err := WaitGroup(cmd.Process.Pid); err != nil {
		t.Errorf("wait for stopped group: %v", err)
	}
	if err := tree.Stop(); err != nil {
		t.Errorf("stop group again: %v", err)
	}
	if tree.CanceledLeader() {
		t.Error("an explicit stop was recorded as cancellation")
	}
}

func TestCleanupFailed_DropsARefusedSignalOnlyWhenTheGroupIsGone(t *testing.T) {
	refused := &os.SyscallError{Syscall: "kill", Err: syscall.EPERM}
	for name, tc := range map[string]struct {
		err, probe error
		want       bool
	}{
		"no error":                   {nil, nil, false},
		"another error, group gone":  {errors.New("boom"), syscall.ESRCH, true},
		"refused, group gone":        {refused, syscall.ESRCH, false},
		"refused, group exists":      {refused, nil, true},
		"refused, probe refused":     {refused, syscall.EPERM, true},
		"refused, probe unclear":     {refused, syscall.EINVAL, true},
		"refused, wrapped gone":      {refused, &os.SyscallError{Syscall: "kill", Err: syscall.ESRCH}, false},
		"wrapped refusal, no answer": {fmt.Errorf("terminate process group: %w", syscall.EPERM), errors.New("unknown"), true},
	} {
		if got := groupStopFailed(tc.err, func() error { return tc.probe }); got != tc.want {
			t.Errorf("%s: groupStopFailed = %v, want %v", name, got, tc.want)
		}
	}
}
