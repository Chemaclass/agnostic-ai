package conversations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const childVariable = "AGNOSTIC_AI_TEST_CHILD"

func TestRunChild_Helper(t *testing.T) {
	out := os.Getenv(childVariable)
	if out == "" {
		t.Skip("runs only as a child of TestRunChild")
	}
	if err := os.WriteFile(out, []byte(os.Args[len(os.Args)-1]), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Exit(7)
}

func TestRunChild_PassesTheBriefAsOneArgumentAndReturnsTheExitCode(t *testing.T) {
	out := filepath.Join(t.TempDir(), "argument")
	brief := "Continues claude:" + idParent + "\n\nSay \"hi\" & echo 100% of %PATH% ^ | > x"

	err := runChild(os.Args[0], []string{"codex", "-test.run=^TestRunChild_Helper$", "--", brief}, append(os.Environ(), childVariable+"="+out))

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || errors.Is(err, errToolNotStarted) {
		t.Fatalf("err = %v, want exit code 7", err)
	}
	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if got, err := io.ReadAll(file); err != nil || string(got) != brief {
		t.Errorf("argument %q, err %v", got, err)
	}
}

func TestRunChild_SaysWhenTheToolDidNotStart(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "codex.exe")
	if err := runChild(missing, []string{"codex", "x"}, nil); !errors.Is(err, errToolNotStarted) {
		t.Errorf("err = %v, want %v", err, errToolNotStarted)
	}
}

func onSystem(t *testing.T, goos string) {
	t.Helper()
	saved := shellSystem
	t.Cleanup(func() { shellSystem = saved })
	shellSystem = goos
}

func TestRunBrief_RefusesWhatCannotTakeTheBriefAndKeepsIt(t *testing.T) {
	for name, tc := range map[string]struct{ goos, path, want string }{
		"a cmd shim":          {"windows", "/npm/codex.cmd", "is not a .exe"},
		"a batch file":        {"windows", "/npm/codex.BAT", "is not a .exe"},
		"another script":      {"windows", "/npm/codex.vbs", "is not a .exe"},
		"an unsupported host": {"freebsd", "/usr/bin/codex", "cannot run a brief"},
	} {
		dir, id := startedBrief(t)
		onSystem(t, tc.goos)
		var ran fakeExec
		run := runner(t, dir, &ran)
		run.LookPath = func(string) (string, error) { return tc.path, nil }

		err := run.Run(id)

		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "brief is kept") {
			t.Errorf("%s: err = %v", name, err)
		}
		if ran.path != "" || len(briefFiles(t, dir)) != 1 {
			t.Errorf("%s: exec %q, briefs %q", name, ran.path, briefFiles(t, dir))
		}
		shellSystem = "darwin"
	}
}

func TestRunBrief_StartsAWindowsExecutableOnce(t *testing.T) {
	dir, id := startedBrief(t)
	onSystem(t, "windows")
	var ran fakeExec
	run := runner(t, dir, &ran)
	run.LookPath = func(string) (string, error) { return "/bin/codex.EXE", nil }

	if err := run.Run(id); err != nil {
		t.Fatal(err)
	}

	if ran.path != "/bin/codex.EXE" || !slices.Equal(ran.argv, []string{"codex", "Continues claude:" + idParent + "\n\nWrite the notes"}) {
		t.Errorf("exec %q %q", ran.path, ran.argv)
	}
	if files := briefFiles(t, dir); len(files) != 0 {
		t.Errorf("the brief is still there: %q", files)
	}
}

func TestRunBrief_KeepsTheBriefWhenTheToolDoesNotStart(t *testing.T) {
	dir, id := startedBrief(t)
	onSystem(t, "windows")
	path := filepath.Join(dir, id+".json")
	want := readBrief(t, path)
	var ran fakeExec
	run := runner(t, dir, &ran)
	run.LookPath = func(string) (string, error) { return "/bin/codex.exe", nil }
	run.Exec = func(string, []string, []string) error {
		return fmt.Errorf("%w: bad image", errToolNotStarted)
	}

	err := run.Run(id)

	if !errors.Is(err, errToolNotStarted) || !strings.Contains(err.Error(), "brief is kept") {
		t.Errorf("err = %v", err)
	}
	if got := readBrief(t, path); got != want {
		t.Errorf("brief %+v, want %+v", got, want)
	}
}

func TestRunBrief_DoesNotKeepABriefTheToolRanAndFailed(t *testing.T) {
	dir, id := startedBrief(t)
	onSystem(t, "windows")
	failed := errors.New("exit status 1")
	var ran fakeExec
	run := runner(t, dir, &ran)
	run.LookPath = func(string) (string, error) { return "/bin/codex.exe", nil }
	run.Exec = func(string, []string, []string) error { return failed }

	if err := run.Run(id); !errors.Is(err, failed) || len(briefFiles(t, dir)) != 0 {
		t.Errorf("err %v, briefs %q", err, briefFiles(t, dir))
	}
}

func TestStart_RefusesAToolTheRunnerCannotStartBeforeWritingOrOpening(t *testing.T) {
	for name, tc := range map[string]struct{ goos, path, want string }{
		"a cmd shim":          {"windows", "/npm/codex.cmd", "is not a .exe"},
		"a batch file":        {"windows", "/npm/codex.bat", "is not a .exe"},
		"an unsupported host": {"freebsd", "/usr/bin/codex", "cannot run a brief"},
	} {
		start := newFakeStart(t, ghosttyChain())
		start.starter.LookPath = func(string) (string, error) { return tc.path, nil }
		onSystem(t, tc.goos)

		_, err := start.starter.Start(context.Background(), request(ToolCodex, "Write the notes"))

		if reason := toolRunnable(tc.goos, tc.path); err == nil || reason == nil || err.Error() != reason.Error() || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v", name, err)
		}
		if files := briefFiles(t, start.starter.BriefsDir); len(files) != 0 || len(start.launcher.calls) != 0 {
			t.Errorf("%s: briefs %q, calls %q", name, files, start.launcher.calls)
		}
		shellSystem = "darwin"
	}
}

func TestStart_NamesThePowerShellWindowOnWindows(t *testing.T) {
	for name, launchFails := range map[string]bool{"opened": false, "not opened": true} {
		start := newFakeStart(t, chain("agnostic-ai", "/bin/zsh", "claude", "/bin/zsh", "/usr/bin/login", "/Applications/Ghostty.app/Contents/MacOS/ghostty"))
		start.starter.LookPath = func(string) (string, error) { return "/bin/codex.exe", nil }
		if launchFails {
			start.launcher.err = errors.New("boom")
		}
		onSystem(t, "windows")

		reply, err := start.starter.Start(context.Background(), request(ToolCodex, "Write the notes"))

		said := reply.Message
		if err != nil {
			said = err.Error()
		}
		if (err != nil) != launchFails || !strings.Contains(said, "PowerShell window") || strings.Contains(said, "Terminal window") {
			t.Errorf("%s: %q", name, said)
		}
		shellSystem = "darwin"
	}
}
