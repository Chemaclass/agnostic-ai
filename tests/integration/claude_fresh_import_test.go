package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportClaude_WarnsOnceAboutAnUnsafeLedgerEntry(t *testing.T) {
	t.Parallel()
	skipEndToEndInShortMode(t)
	dir := t.TempDir()
	files := map[string]string{
		"agnostic-ai.yaml":         "version: 1\ntargets: [claude]\n",
		".claude/CLAUDE.md":        "# Project\n",
		".agnostic-ai/.sync-state": `{"outputs":["../outside.md"],"output_sums":{"../outside.md":"old"}}`,
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(body), 0o644))
	}
	cmd := exec.CommandContext(t.Context(), builtBinary(t), "import", "claude")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("import claude: %v\n%s", err, &stderr)
	}
	if count := bytes.Count(stderr.Bytes(), []byte("skipped an entry outside the project or inside .git")); count != 1 ||
		!bytes.Contains(stderr.Bytes(), []byte("../outside.md")) {
		t.Errorf("stderr = %q, want one warning about ../outside.md", stderr.String())
	}
}

// A fresh `import claude` needs no manual edit before lint and sync are
// quiet, and sync writes the Claude files the project started with (#1327).
func TestImportClaude_FreshImportLeavesLintAndSyncQuiet(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	skill := "---\nname: style\ndescription: Style guide.\nallowed-tools: Read, Grep\n---\n\nBody.\n"
	command := "---\ndescription: Fix a bug\nallowed-tools: [Read, Edit]\n---\n\nFix it.\n"
	files := map[string]string{
		"agnostic-ai.yaml":              "version: 1\ntargets: [claude, codex]\n",
		".claude/CLAUDE.md":             "# Project\n",
		".claude/skills/style/SKILL.md": skill,
		".claude/commands/fix.md":       command,
		".claude/templates/post.md":     "template\n",
		".claude/settings.json":         `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"exit 0"}]}]}}` + "\n",
	}
	for name, body := range files {
		must(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}

	runCmd(t, "import", "claude")
	runCmd(t, "sync")
	runCmd(t, "lint", "--strict")
	runCmd(t, "sync", "--check")

	assertContains(t, filepath.Join(dir, ".claude/skills/style/SKILL.md"), "\nallowed-tools: Read, Grep\n")
	assertContains(t, filepath.Join(dir, ".claude/commands/fix.md"), "\nallowed-tools:\n  - Read\n  - Edit\n")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/hooks/pretooluse-bash-exit-0.yaml"), "description: Runs `exit 0` on PreToolUse for Bash.")
	assertAbsent(t, filepath.Join(dir, ".agents/skills/style/SKILL.md"), "allowed-tools")
}
