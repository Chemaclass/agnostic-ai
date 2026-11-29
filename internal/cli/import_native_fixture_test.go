package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// nativeImportProject is a project with hand-written Claude Code and
// Cursor files and a config that enables targets, the working directory
// of the test.
func nativeImportProject(t *testing.T, targets string) string {
	t.Helper()
	dir := testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+targets+"]\n")
	writeFile(t, "CLAUDE.md", "# Project\n\nUse tabs.\n")
	writeFile(t, ".claude/agents/a.md", "---\nname: a\ndescription: agent a\n---\nDo things.\n")
	writeFile(t, ".claude/skills/s/SKILL.md", "---\nname: s\ndescription: skill s\n---\nSkill body.\n")
	writeFile(t, ".claude/rules/x.md", "---\ndescription: rule x\n---\nRule x body.\n")
	writeFile(t, ".mcp.json", `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs"]}}}`+"\n")
	writeFile(t, ".cursor/rules/y.mdc", "---\ndescription: rule y\nalwaysApply: true\n---\nRule y body.\n")
	return dir
}

// importOutput runs the CLI with args and returns what it printed on
// standard output, the summary log included, and on standard error.
func importOutput(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	stderr = captureStderr(t, func() {
		stdout = captureStdout(t, func() {
			prev := logOut
			logOut = os.Stdout
			defer func() { logOut = prev }()
			root := NewRootCmd("test")
			root.SetOut(os.Stdout)
			root.SetErr(os.Stderr)
			root.SetArgs(args)
			err = root.Execute()
		})
	})
	return stdout, stderr, err
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}
