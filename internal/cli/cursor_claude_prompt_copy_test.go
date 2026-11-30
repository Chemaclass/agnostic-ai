package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Cursor loads prompt handlers from Claude Code's settings too
// (cursor.com/docs/reference/third-party-hooks, Supported features).
// Gemini runs a command override, so hook run has a result to judge.
func TestLintAndHookRun_CursorCountsAClaudePromptCopy(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, gemini, cursor]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "review.yaml"), "name: review\nevent: Stop\ntype: prompt\nprompt: Check the work is done.\nx-gemini:\n  event: AfterAgent\n  command: 'cat >/dev/null'\n")
	out, _ := runCLI(t, "lint")
	if !strings.Contains(out, "LINT070") || !strings.Contains(out, cursor.ClaudeCopyNote) {
		t.Errorf("lint must say Cursor runs the Claude Code copy:\n%s", out)
	}
	writeFile(t, filepath.Join(dir, "payload.json"), "{}\n")
	mustSync(t)
	out, err := runHookRun(t, "review", "--target", "gemini", "--target", "cursor", "--payload", "payload.json", "--expect", "allow")
	if err != nil || !strings.Contains(out, cursor.ClaudeCopyNote) {
		t.Errorf("Cursor runs the Claude Code prompt copy, so --expect must not fail on it: %v\n%s", err, out)
	}
}
