package ownedprocess

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const ownedFixture = "AGNOSTIC_AI_OWNED_PROCESS_FIXTURE"

func TestWindowsStart_CancellationStopsAnOwnedChildAndItsMember(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestWindowsOwnedProcessFixture$")
	cmd.Env = append(os.Environ(), ownedFixture+"=leader")
	ready, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Start(ctx, cmd, KeepNaturalExit)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = tree.Stop()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	}()

	line, err := bufio.NewReader(ready).ReadString('\n')
	if err != nil {
		t.Fatalf("read fixture member PID: %v", err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
	if err != nil {
		t.Fatalf("decode fixture member PID: %v", err)
	}
	member, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatalf("open fixture member: %v", err)
	}
	defer func() { _ = windows.CloseHandle(member) }()

	leader, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatalf("open fixture leader: %v", err)
	}
	defer func() { _ = windows.CloseHandle(leader) }()

	cancel()
	if err := cmd.Wait(); err == nil || !tree.CanceledLeader() {
		t.Errorf("wait = %v, canceled leader = %v", err, tree.CanceledLeader())
	}
	if err := tree.Stop(); err != nil {
		t.Errorf("stop owned process tree: %v", err)
	}
	if state, err := windows.WaitForSingleObject(member, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Errorf("fixture member wait = %d, %v, want exited", state, err)
	}
	if state, err := windows.WaitForSingleObject(leader, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Errorf("fixture leader wait = %d, %v, want exited", state, err)
	}
}

func TestWindowsStart_ReapsTheLeaderOnCanceledStartup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestWindowsOwnedProcessFixture$")
	cmd.Env = append(os.Environ(), ownedFixture+"=member")
	tree, err := Start(ctx, cmd)
	if tree != nil {
		_ = tree.Stop()
		_ = cmd.Wait()
	}
	if tree != nil || !errors.Is(err, context.Canceled) || cmd.ProcessState == nil {
		t.Errorf("start returned tree %t, error %v and reaped %t", tree != nil, err, cmd.ProcessState != nil)
	}
}

func TestWindowsStop_EndsJobMembersBeforeClosingTheJob(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestWindowsOwnedProcessFixture$")
	cmd.Env = append(os.Environ(), ownedFixture+"=leader")
	ready, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, observer := startObservedTree(t, cmd)
	line, err := bufio.NewReader(ready).ReadString('\n')
	if err != nil {
		t.Fatalf("read fixture member PID: %v", err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(line), 10, 32)
	if err != nil {
		t.Fatalf("decode fixture member PID: %v", err)
	}
	member, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatalf("open fixture member: %v", err)
	}
	defer func() { _ = windows.CloseHandle(member) }()
	leader, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatalf("open fixture leader: %v", err)
	}
	defer func() { _ = windows.CloseHandle(leader) }()

	if err := tree.stop(); err != nil {
		t.Errorf("stop owned process tree: %v", err)
	}
	// The observer handle keeps the job open, so the tree's close killed nothing.
	if pids, err := jobProcessIDs(observer, time.Now().Add(3*time.Second)); err != nil || len(pids) != 0 {
		t.Errorf("job members after stop = %v, %v, want none", pids, err)
	}
	if state, err := windows.WaitForSingleObject(member, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Errorf("fixture member wait = %d, %v, want exited", state, err)
	}
	if state, err := windows.WaitForSingleObject(leader, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Errorf("fixture leader wait = %d, %v, want exited", state, err)
	}
	_ = cmd.Wait()
}

// startObservedTree starts cmd the way start does and also returns a second
// handle to its job, so the job outlives the tree's own close.
func startObservedTree(t *testing.T, cmd *exec.Cmd) (*windowsTree, windows.Handle) {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := setOwnedJobLimit(job, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE); err != nil {
		_ = closeJob(job)
		t.Fatal(err)
	}
	var observer windows.Handle
	self := windows.CurrentProcess()
	if err := windows.DuplicateHandle(self, job, self, &observer, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		_ = closeJob(job)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = windows.TerminateJobObject(observer, 1)
		_ = closeJob(observer)
	})
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		_ = closeJob(job)
		t.Fatal(err)
	}
	tree := &windowsTree{cmd: cmd, job: job, finish: func() error { return closeJob(job) }}
	t.Cleanup(func() {
		_ = tree.stop()
		if cmd.ProcessState == nil {
			_ = cmd.Wait()
		}
	})
	if err := assignOwnedProcess(job, cmd.Process); err != nil {
		t.Fatal(err)
	}
	tree.assigned = true
	if err := resumeOwnedProcess(cmd.Process); err != nil {
		t.Fatal(err)
	}
	return tree, observer
}

func TestWindowsOwnedProcessFixture(t *testing.T) {
	switch os.Getenv(ownedFixture) {
	case "leader":
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestWindowsOwnedProcessFixture$")
		cmd.Env = append(os.Environ(), ownedFixture+"=member")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Println(cmd.Process.Pid)
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	case "member":
		time.Sleep(20 * time.Second)
	}
}
