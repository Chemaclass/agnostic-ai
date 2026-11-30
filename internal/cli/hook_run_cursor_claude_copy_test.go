package cli

import (
	"strings"
	"testing"
)

// A hook whose commands sit only under x-codex and x-cursor gives Claude
// Code no handler, so there is no copy for Cursor to run: --expect fails
// and nothing names a Claude Code copy.
func TestHookRun_CursorWithNoClaudeHandlerFailsExpect(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\n"+
		"x-codex:\n  command: 'cat >/dev/null; exit 2'\nx-cursor:\n  command: 'cat >/dev/null; exit 2'\n")
	mustSync(t)
	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	const want = "hook guard: expected block, got codex block, cursor not run (cursor has no PreToolUse event)"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q\n%s", err, want, out)
	}
	if strings.Contains(out, "Claude Code copy") {
		t.Errorf("Claude Code gets no handler, so no note about a copy:\n%s", out)
	}
	out, _ = runCLI(t, "lint")
	if !strings.Contains(out, `LINT070 [warn] .agnostic-ai/hooks/guard.yaml: Hook "guard" reaches cursor with event PreToolUse`) || strings.Contains(out, "Claude Code copy") {
		t.Errorf("lint must warn without naming a Claude Code copy:\n%s", out)
	}
}

// An x-claude.event override decides the event of the Claude Code copy.
func TestHookRun_CursorReadsTheClaudeEventOverride(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: Notification\nmatcher: Bash\nx-claude:\n  event: PreToolUse\ncommand: 'cat >/dev/null; exit 2'\n")
	mustSync(t)
	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	if err != nil || !strings.Contains(out, "claude: block (exit 2") || !strings.Contains(out, "Cursor runs the Claude Code copy") {
		t.Errorf("err = %v\n%s", err, out)
	}
}
