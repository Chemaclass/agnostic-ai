package testutil

import (
	"fmt"
	"os"
	"testing"
)

var isolatedEnvKeys = []string{"AGNOSTIC_AI_HOME", "AGNOSTIC_AI_TARGET", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "CLAUDE_PROJECT_DIR", "GEMINI_PROJECT_DIR", "CURSOR_PROJECT_DIR", "QODER_PROJECT_DIR", "FACTORY_PROJECT_DIR", "DEVIN_PROJECT_DIR", "TRAE_PROJECT_DIR", "OPENHANDS_PROJECT_DIR", "AUGMENT_PROJECT_DIR"}

// RunWithIsolatedHome sets the process environment through test exit.
func RunWithIsolatedHome(m *testing.M) int {
	if err := DisableGitBackgroundWork(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	home, err := os.MkdirTemp("", "agnostic-cli-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	for _, key := range isolatedEnvKeys {
		if err := os.Unsetenv(key); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if err := TrustTempFolderInUserConfig(home); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	return code
}
