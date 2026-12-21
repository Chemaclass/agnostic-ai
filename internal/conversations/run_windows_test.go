package conversations

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func windowsBrief(t *testing.T, tool string) (BriefRunner, string) {
	t.Helper()
	start := newFakeStart(t, ghosttyChain(), "codex")
	if _, err := start.starter.Start(context.Background(), request(ToolCodex, "Say \"hi\" & echo 100% of %PATH% ^ | > x")); err != nil {
		t.Fatal(err)
	}
	onSystem(t, "windows")
	return BriefRunner{
		BriefsDir: start.starter.BriefsDir,
		LookPath:  func(string) (string, error) { return tool, nil },
		Exec:      ExecTool,
		Environ:   os.Environ,
	}, tabLine.FindStringSubmatch(start.launcher.calls[0])[1]
}

func TestRunBrief_StartsTheToolOnceOnWindows(t *testing.T) {
	out := filepath.Join(t.TempDir(), "argument")
	runner, id := windowsBrief(t, os.Args[0])
	t.Setenv(childVariable, out)

	err := runner.Run(id)

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("err = %v, want the tool's exit code 7", err)
	}
	want := "Continues claude:" + idParent + "\n\nSay \"hi\" & echo 100% of %PATH% ^ | > x"
	if got, err := os.ReadFile(out); err != nil || string(got) != want {
		t.Errorf("argument %q, err %v, want %q", got, err, want)
	}
	if files := briefFiles(t, runner.BriefsDir); len(files) != 0 {
		t.Errorf("the brief is still there: %q", files)
	}
}

func TestRunBrief_KeepsTheBriefOfAMissingToolOnWindows(t *testing.T) {
	runner, id := windowsBrief(t, filepath.Join(t.TempDir(), "codex.exe"))
	for range 2 {
		if err := runner.Run(id); !errors.Is(err, errToolNotStarted) {
			t.Fatalf("err = %v, want %v", err, errToolNotStarted)
		}
		if files := briefFiles(t, runner.BriefsDir); len(files) != 1 {
			t.Fatalf("briefs %q, want the brief kept", files)
		}
	}
}
