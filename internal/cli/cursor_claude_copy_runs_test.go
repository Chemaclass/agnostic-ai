package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// claudeHookCommands returns every command .claude/settings.json holds.
func claudeHookCommands(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, groups := range doc.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				out = append(out, h.Command)
			}
		}
	}
	return out
}

// The Claude Code copy of a portable hook exits under Cursor only when
// Cursor writes its own copy. When sync leaves Cursor's copy out, the
// Claude Code copy is the one Cursor runs, so it must run the guard.
func TestSync_ClaudeCopySkipsUnderCursorOnlyWhenCursorWritesItsOwn(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("runs the portable hook wrapper with bash")
	}
	skipWithoutPOSIXShell(t)
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	writeFile(t, filepath.Join(dir, "guard.sh"), "#!/bin/sh\ncat >/dev/null\necho ran > ran.txt\n")
	if err := os.Chmod(filepath.Join(dir, "guard.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml")
	writeFile(t, spec, "name: guard\non: before-tool\nmatch: shell\ncommand: ./guard.sh\nx-cursor:\n  event: PreToolUse\n")
	runSyncOK(t, "--gitignore=off")
	commands := claudeHookCommands(t)
	if len(commands) != 1 {
		t.Fatalf("claude commands = %q, want one", commands)
	}
	run := exec.Command("sh", "-c", commands[0])
	run.Env = append(os.Environ(), "AGNOSTIC_AI_TARGET=cursor", "CLAUDE_PROJECT_DIR="+dir)
	run.Stdin = strings.NewReader(`{"tool_name":"Bash","tool_input":{"command":"ls"}}`)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("command %q: %v\n%s", commands[0], err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "ran.txt")); err != nil {
		t.Errorf("under Cursor the Claude Code copy must run the guard, since Cursor has no copy of its own: %q", commands[0])
	}

	writeFile(t, spec, "name: guard\non: before-tool\nmatch: shell\ncommand: ./guard.sh\n")
	runSyncOK(t, "--gitignore=off")
	commands = claudeHookCommands(t)
	if len(commands) != 1 || adapters.StripCursorGuard(commands[0]) == commands[0] {
		t.Errorf("a hook Cursor writes natively keeps the Claude Code copy's guard: %q", commands)
	}
}
