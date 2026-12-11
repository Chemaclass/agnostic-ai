package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// End-to-end: nested-only .claude/CLAUDE.md propagates to both the claude
// (CLAUDE.md) and codex (AGENTS.md) entry-points after sync.
func TestImportClaudeNestedThenSync_PropagatesToCodex(t *testing.T) {
	dir := t.TempDir()
	body := "# phel-doom\n\nNested instructions body for every tool.\n"
	writeFile(t, filepath.Join(dir, ".claude/CLAUDE.md"), body)

	if err := importFromClaude(dir, rootSources(), defaultClaudeLayout()); err != nil {
		t.Fatal(err)
	}
	writeMinimalConfig(t, dir, ".agnostic-ai")

	t.Chdir(dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude,codex"})
	silence(t)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(agents), "Nested instructions body for every tool.") {
		t.Errorf("AGENTS.md missing shared body (%v): %q", err, agents)
	}
	if claude, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); err != nil || !strings.Contains(string(claude), "@AGENTS.md") {
		t.Errorf("CLAUDE.md should import AGENTS.md (%v): %q", err, claude)
	}
}

// importFromClaude → claude adapter Emit round-trips the helpers
// without losing CLAUDE.md, README.md, statusline.sh (and its exec bit).
func TestImportClaudeThenSync_HelperFilesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".claude/CLAUDE.md"), "memory body\n")
	writeFile(t, filepath.Join(dir, ".claude/README.md"), "docs\n")
	scriptPath := filepath.Join(dir, ".claude/statusline.sh")
	writeFile(t, scriptPath, "#!/bin/sh\necho hi\n")
	if err := os.Chmod(scriptPath, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "# Project\n")

	if err := importFromClaude(dir, rootSources(), defaultClaudeLayout()); err != nil {
		t.Fatal(err)
	}

	// Wipe the native dir to prove the round-trip rebuilds from overlay.
	if err := os.RemoveAll(filepath.Join(dir, ".claude")); err != nil {
		t.Fatal(err)
	}
	// Recreate empty .claude/ so sync writes into a fresh tree without
	// hitting the agnostic-managed entrypoint overwrite warning.
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	writeMinimalConfig(t, dir, ".agnostic-ai")
	t.Chdir(dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	silence(t)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	for _, want := range []struct {
		name string
		body string
	}{
		{"CLAUDE.md", "memory body\n"},
		{"README.md", "docs\n"},
		{"statusline.sh", "#!/bin/sh\necho hi\n"},
	} {
		got, err := os.ReadFile(filepath.Join(dir, ".claude", want.name))
		if err != nil {
			t.Errorf("restored %s missing: %v", want.name, err)
			continue
		}
		if string(got) != want.body {
			t.Errorf("%s body drift: got %q want %q", want.name, got, want.body)
		}
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, ".claude/statusline.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("restored statusline.sh lost exec bit: mode=%v", info.Mode().Perm())
		}
	}
}
