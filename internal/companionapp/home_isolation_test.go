package companionapp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) (code int) {
	if err := testutil.DisableGitBackgroundWork(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	testHome, err := os.MkdirTemp("", "agnostic-companion-cli-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := os.RemoveAll(testHome); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}()
	for key, value := range map[string]string{
		"HOME": testHome, "USERPROFILE": testHome,
		"XDG_CACHE_HOME": filepath.Join(testHome, "cache"),
	} {
		if err := os.Setenv(key, value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if err := os.Unsetenv("AGNOSTIC_AI_HOME"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}
