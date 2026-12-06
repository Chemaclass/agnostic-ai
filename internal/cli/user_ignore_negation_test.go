package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A committed `!` line on a folder the user ignores globally cannot hand
// sync a file in it, in a real run or in a preview (#4580).
func TestSync_RefusesAFileInAFolderTheUserIgnoresThatTheRepositoryReincludes(t *testing.T) {
	for _, args := range [][]string{{"sync"}, {"sync", "--plan"}, {"use", "codex", "--dry-run"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			root, _ := instructionsProject(t)
			global := filepath.Join(t.TempDir(), "ignore")
			writeFile(t, global, "secrets/\n")
			gitconfig := filepath.Join(t.TempDir(), "gitconfig")
			writeFile(t, gitconfig, "[core]\n\texcludesFile = "+filepath.ToSlash(global)+"\n")
			t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
				t.Skipf("git init: %v\n%s", err, out)
			}
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "!secrets/\n")
			writeFile(t, filepath.Join(root, "secrets", "token"), "TOPSECRET\n")
			writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Notes.\n\n@secrets/token\n")

			out, err := runCLI(t, args...)
			if err == nil || !strings.Contains(err.Error(), "Git ignores it") {
				t.Fatalf("want a refusal, got %v\n%s", err, out)
			}
			if strings.Contains(out, "TOPSECRET") {
				t.Errorf("the output holds the secret:\n%s", out)
			}
			if data, _ := os.ReadFile(filepath.Join(root, "AGENTS.md")); strings.Contains(string(data), "TOPSECRET") {
				t.Errorf("AGENTS.md holds the secret")
			}
		})
	}
}
