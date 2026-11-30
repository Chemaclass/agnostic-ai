package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// Sync never writes an unmanaged .claude/settings.json, so Cursor runs
// no Claude Code copy from it, whatever the file holds.
func TestHookRun_CursorCountsNoClaudeCopyFromAnUnmanagedSettingsFile(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor]\nsync:\n  unmanaged: [.claude/settings.json]\n")
	writeFile(t, filepath.Join(dir, ".claude", "settings.json"), "{}\n")
	mustSync(t)
	out, err := runHookRun(t, "guard", "--target", "codex", "--target", "cursor", "--bash", "ls", "--expect", "block")
	const want = "hook guard: expected block, got codex block, cursor not run (cursor has no PreToolUse event)"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q\n%s", err, want, out)
	}
	if strings.Contains(out, "Claude Code copy") {
		t.Errorf("no Claude Code copy sync writes, so no note about one:\n%s", out)
	}
}
