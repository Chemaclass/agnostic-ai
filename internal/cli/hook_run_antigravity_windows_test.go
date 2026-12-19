package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestHookRun_AntigravityRunsACommandThroughCmdOnWindows(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [antigravity]\n")
	script := filepath.Join(dir, ".agnostic-ai", "scripts", "guard dir", "guard.cmd")
	writeFile(t, script, "@echo off\r\nmore >nul\r\necho {\"decision\":\"deny\"}\r\n")
	command := `"` + script + `"`
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "protect-files.yaml"), "name: protect-files\nevent: PreToolUse\ncommand: '"+strings.ReplaceAll(command, "'", "''")+"'\n")
	mustSync(t)

	out, err := runHookRun(t, "protect-files", "--target", "antigravity", "--bash", "rm -rf /", "--expect", "block", "--include-assumed")
	if err != nil || !strings.Contains(out, "antigravity: block (exit 0") || strings.Contains(out, "not run") {
		t.Errorf("a quoted path with a space must run under cmd.exe and deny: %v\n%s", err, out)
	}
}
