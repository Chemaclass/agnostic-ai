package conversations

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const (
	jobFixtureMode = "AGNOSTIC_AI_CONVERSATION_JOB_FIXTURE"
	jobFixtureDir  = "AGNOSTIC_AI_CONVERSATION_JOB_FIXTURE_DIR"
	jobFixtureExe  = "AGNOSTIC_AI_CONVERSATION_JOB_FIXTURE_EXE"
)

func TestConversationProcess_RejectedWindowsStartClosesPipes(t *testing.T) {
	shim := filepath.Join(t.TempDir(), "fixture.cmd")
	if err := os.WriteFile(shim, []byte("@exit /b 0\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cmd := exec.CommandContext(ctx, shim, "100%")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	want := "invalid argument for conversation launcher " + shim
	if _, err := startConversationProcess(ctx, cmd); err == nil || err.Error() != want {
		t.Errorf("start error = %v, want %q", err, want)
	}
	if cmd.Process != nil {
		t.Error("the rejected command started a process")
	}
	if err := in.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("exec did not close the input pipe, got %v", err)
	}
	if err := out.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("exec did not close the output pipe, got %v", err)
	}
}

func TestConversationProcess_StopsWindowsShimDescendants(t *testing.T) {
	tests := []struct {
		name, toolArg string
		timeout       bool
	}{
		{"catalog", "--pure", false},
		{"catalog deadline", "--pure", true},
		{"rename", "app-server", false},
		{"rename deadline", "app-server", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			shim := filepath.Join(dir, "test & %AGNOSTIC_AI_UNUSED% shim.cmd")
			script := "@echo off\r\n" +
				`if not "%~1"=="` + tc.toolArg + `" exit /b 31` + "\r\n" +
				`"%` + jobFixtureExe + `%" "-test.run=^TestConversationProcessJobFixture$"` + "\r\n"
			if err := os.WriteFile(shim, []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { releaseConversationJobFixture(t, dir) })
			mode := "codex"
			if tc.toolArg == "--pure" {
				mode = "opencode"
			}
			ctx := context.Background()
			if tc.timeout {
				ctx = deadlineOnceFileExists(t, filepath.Join(dir, "ready"))
				mode = "wait"
			}
			command := func(ctx context.Context) *exec.Cmd {
				cmd := exec.CommandContext(ctx, shim, tc.toolArg)
				cmd.Env = append(os.Environ(), jobFixtureMode+"="+mode, jobFixtureDir+"="+dir, jobFixtureExe+"="+exe)
				return cmd
			}
			if tc.toolArg == "--pure" {
				var rows []OpenCodeSession
				rows, err = readOpenCodeCatalog(ctx, dir, command)
				if !tc.timeout && (len(rows) != 2 || rows[0].ID != "one") {
					t.Errorf("catalog rows = %+v, want the fixture sessions", rows)
				}
			} else {
				server := &codexAppServer{command: func(ctx context.Context) (*exec.Cmd, error) {
					return command(ctx), nil
				}}
				err = server.SetName(ctx, renamedCodexThread, "Fixture name")
			}
			if tc.timeout && !errors.Is(err, context.DeadlineExceeded) || !tc.timeout && err != nil {
				t.Errorf("deadline=%t, result=%+v", tc.timeout, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "ready")); err != nil {
				t.Fatalf("shim child did not start its descendant: %v", err)
			}
			for _, name := range []string{"agent.lock", "descendant.lock"} {
				file, err := os.Open(filepath.Join(dir, name))
				if err != nil {
					t.Errorf("%s still held when the command returned: %v", name, err)
				} else {
					_ = file.Close()
				}
			}
		})
	}
}

func TestConversationProcessJobFixture(t *testing.T) {
	mode := os.Getenv(jobFixtureMode)
	if mode == "" {
		return
	}
	dir := os.Getenv(jobFixtureDir)
	lockName := "agent.lock"
	if mode == "descendant" {
		lockName = "descendant.lock"
	}
	path, err := windows.UTF16PtrFromString(filepath.Join(dir, lockName))
	if err != nil {
		t.Fatal(err)
	}
	// Each process holds its own file without sharing until it exits.
	lock, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.CREATE_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(lock) }()
	if mode == "descendant" {
		if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		waitForConversationJobFixtureRelease(dir)
		os.Exit(0)
	}
	go func() {
		waitForConversationJobFixtureRelease(dir)
		os.Exit(0)
	}()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	descendant := exec.Command(exe, "-test.run=^TestConversationProcessJobFixture$")
	descendant.Env = append(os.Environ(), jobFixtureMode+"=descendant")
	descendant.Stdout = os.Stdout
	if err := descendant.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = descendant.Wait() }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("descendant did not reach the fixture")
		}
		time.Sleep(10 * time.Millisecond)
	}
	switch mode {
	case "wait":
		waitForConversationJobFixtureRelease(dir)
		os.Exit(0)
	case "codex":
		t.Setenv("FAKE_CODEX_APP_SERVER", "accept")
		t.Setenv("FAKE_CODEX_LOG", filepath.Join(dir, "rename.jsonl"))
		TestFakeCodexAppServer(t)
	case "opencode":
		t.Setenv("AGNOSTIC_TEST_ACP_AGENT", "linger")
		TestOpenCodeCatalogAgent(t)
	}
}

func waitForConversationJobFixtureRelease(dir string) {
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func releaseConversationJobFixture(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0o600); err != nil {
		t.Error(err)
	}
	for _, name := range []string{"agent.lock", "descendant.lock"} {
		deadline := time.Now().Add(3 * time.Second)
		for {
			file, err := os.Open(filepath.Join(dir, name))
			if err == nil {
				_ = file.Close()
				break
			}
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("fixture did not release %s: %v", name, err)
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
