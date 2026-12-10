package hookrun

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const (
	hookTreeFixture     = "AGNOSTIC_AI_HOOK_TREE_FIXTURE"
	hookTreeFixtureFile = "AGNOSTIC_AI_HOOK_TREE_FIXTURE_FILE"
)

func TestRun_WindowsTimeoutEndsTheHookAndItsChild(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pids := filepath.Join(dir, "pids")
	env := append(os.Environ(), hookTreeFixture+"=leader", hookTreeFixtureFile+"="+pids)
	done := make(chan Result, 1)
	go func() {
		done <- Run([]string{exe, "-test.run=^TestRun_WindowsHookTreeFixture$"}, dir, env, nil, 5*time.Second)
	}()
	leader, child := openHookTree(t, pids, done)

	var r Result
	select {
	case r = <-done:
	case <-time.After(time.Minute):
		t.Fatal("the hook run did not return")
	}
	if !r.TimedOut || r.StartErr != nil {
		t.Errorf("result = %+v, want a timeout", r)
	}
	if state, err := windows.WaitForSingleObject(leader, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Errorf("hook process wait = %d, %v, want exited", state, err)
	}
	if state, err := windows.WaitForSingleObject(child, 3000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Errorf("hook child wait = %d, %v, want exited once the run returned", state, err)
	}
}

// openHookTree waits for the fixture to report its process IDs and opens
// both processes while they run, so a reused process ID cannot pass.
func openHookTree(t *testing.T, pids string, done <-chan Result) (leader, child windows.Handle) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		data, err := os.ReadFile(pids)
		if err == nil {
			var leaderPID, childPID uint32
			if _, err := fmt.Sscanf(string(data), "%d %d", &leaderPID, &childPID); err != nil {
				t.Fatalf("decode fixture process IDs %q: %v", data, err)
			}
			return openHookProcess(t, leaderPID), openHookProcess(t, childPID)
		}
		select {
		case r := <-done:
			t.Fatalf("the hook run returned before its child started: %+v", r)
		case <-deadline:
			t.Fatal("the hook did not start its child")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func openHookProcess(t *testing.T, pid uint32) windows.Handle {
	t.Helper()
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		t.Fatalf("open hook process %d: %v", pid, err)
	}
	t.Cleanup(func() {
		if state, err := windows.WaitForSingleObject(handle, 0); err == nil && state == uint32(windows.WAIT_TIMEOUT) {
			_ = windows.TerminateProcess(handle, 1)
			_, _ = windows.WaitForSingleObject(handle, 5000)
		}
		_ = windows.CloseHandle(handle)
	})
	return handle
}

func TestRun_WindowsHookTreeFixture(t *testing.T) {
	switch os.Getenv(hookTreeFixture) {
	case "leader":
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		child := exec.Command(exe, "-test.run=^TestRun_WindowsHookTreeFixture$")
		child.Env = append(os.Environ(), hookTreeFixture+"=child")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		// The rename publishes both IDs at once.
		path := os.Getenv(hookTreeFixtureFile)
		if err := os.WriteFile(path+".tmp", fmt.Appendf(nil, "%d %d", os.Getpid(), child.Process.Pid), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
	case "child":
		time.Sleep(time.Minute)
	}
}
