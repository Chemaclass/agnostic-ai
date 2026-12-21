package cli

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

func TestConversationsRun_PassesOnTheToolsExitCodeWithoutAMessage(t *testing.T) {
	if os.Getenv("AGNOSTIC_AI_TEST_EXIT") != "" {
		os.Exit(7)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestConversationsRun_PassesOnTheToolsExitCodeWithoutAMessage$")
	child.Env = append(os.Environ(), "AGNOSTIC_AI_TEST_EXIT=1")
	failed := child.Run()
	saved := runBrief
	t.Cleanup(func() { runBrief = saved })
	runBrief = func(string) error { return failed }
	cmd := newConversationsRunCmd()

	err := cmd.RunE(cmd, []string{"id"})

	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || ErrorText(err) != "" {
		t.Errorf("err = %v, want exit code 7 and no message", err)
	}
}
