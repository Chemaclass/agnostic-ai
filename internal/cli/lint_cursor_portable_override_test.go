package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A portable hook whose x-cursor.event Cursor lacks: sync leaves it out
// of .cursor/hooks.json, and lint, which LSP shares, says so.
func TestLint_CursorFlagsAPortableHookWithADroppedCursorEvent(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), "name: guard\non: before-tool\nmatch: shell\ncommand: ./guard.sh\nx-cursor:\n  event: PreToolUse\n")
	out, _ := runCLI(t, "lint")
	if !strings.Contains(out, "LINT070") || !strings.Contains(out, `Hook "guard" reaches cursor with event PreToolUse`) {
		t.Errorf("lint must flag the dropped Cursor event:\n%s", out)
	}
}

// The editor reads the same finding through the language server.
func TestLSPLinter_CursorFlagsAPortableHookWithADroppedCursorEvent(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), "name: guard\non: before-tool\nmatch: shell\ncommand: ./guard.sh\nx-cursor:\n  event: PreToolUse\n")
	diagnostics, err := lspLinter(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range diagnostics {
		for _, d := range list {
			if d.Code == "LINT070" && strings.Contains(d.Message, `Hook "guard" reaches cursor with event PreToolUse`) {
				return
			}
		}
	}
	t.Errorf("no LINT070 diagnostic: %+v", diagnostics)
}
