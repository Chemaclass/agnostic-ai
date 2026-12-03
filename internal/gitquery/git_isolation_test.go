package gitquery

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestMain(m *testing.M) {
	if err := testutil.DisableGitBackgroundWork(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestIsolateGitCommand_TurnsOffRepositoryCommandsBeforeTheSubcommand(t *testing.T) {
	cmd := isolateGitCommand(exec.Command("git", "-C", "repo", "ls-files"))

	want := []string{"git", "-c", "core.fsmonitor=false", "-c", "log.showSignature=false", "-C", "repo", "ls-files"}
	if !slices.Equal(cmd.Args, want) {
		t.Errorf("args = %q, want %q", cmd.Args, want)
	}
}
