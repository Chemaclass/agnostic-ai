package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With outputs.claude.dir moved, Claude Code's settings land where Cursor
// does not read them, so Cursor runs no copy.
func TestHookRun_CursorCountsNoClaudeCopyWhenClaudeSettingsMove(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor]\noutputs:\n  claude:\n    dir: .claude-alt\n")
	mustSync(t)
	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	if err == nil || !strings.Contains(err.Error(), "cursor not run (cursor has no PreToolUse event)") {
		t.Errorf("err = %v\n%s", err, out)
	}
	if strings.Contains(out, "Claude Code copy") {
		t.Errorf("no Claude Code copy Cursor reads, so no note about one:\n%s", out)
	}
	if body, err := os.ReadFile(filepath.Join(".cursor", "hooks.json")); err == nil && strings.Contains(string(body), "sessionStart") {
		t.Errorf("no copy runs on Cursor, so no target hook:\n%s", body)
	}
	out, _ = runCLI(t, "lint")
	if !strings.Contains(out, "LINT070") || strings.Contains(out, "Claude Code copy") {
		t.Errorf("lint must warn without naming a Claude Code copy:\n%s", out)
	}
}
