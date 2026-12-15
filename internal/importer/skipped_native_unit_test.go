package importer

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestImportFromCursor_ReadsMCPFileAndLegacyRules(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".cursor", "mcp.json"), handWrittenCursorMCP)
	writeFile(t, filepath.Join(dir, ".cursorrules"), "Legacy rule: prefer tabs.\n")

	if err := importFromCursor(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(dir, "mcps", "linear.yaml")); !strings.Contains(got, "https://mcp.linear.app/sse") {
		t.Errorf("mcps/linear.yaml = %q", got)
	}
	got := readFile(t, filepath.Join(dir, "rules", "cursorrules.md"))
	for _, want := range []string{"alwaysApply: true", "Legacy rule: prefer tabs."} {
		if !strings.Contains(got, want) {
			t.Errorf("rules/cursorrules.md lacks %q:\n%s", want, got)
		}
	}
}

func TestImportFromCopilot_ReadsPromptFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".github", "prompts", "plan.prompt.md"),
		"---\ndescription: Plan a feature\nmode: agent\n---\nPlan the feature step by step.\n")

	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	got := readFile(t, filepath.Join(dir, "commands", "plan.md"))
	for _, want := range []string{"description: Plan a feature", "Plan the feature step by step."} {
		if !strings.Contains(got, want) {
			t.Errorf("commands/plan.md lacks %q:\n%s", want, got)
		}
	}
}

// OpenCode reads the singular agent/ and command/ folders as well; the
// plural one wins a name both hold.
func TestImportFromOpencode_ReadsSingularFolders(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".opencode", "agent", "planner.md"), "---\ndescription: Plans work\nmode: subagent\n---\nPlan the work.\n")
	writeFile(t, filepath.Join(dir, ".opencode", "command", "test.md"), "---\ndescription: Run tests\n---\nRun the test suite.\n")
	writeFile(t, filepath.Join(dir, ".opencode", "command", "lint.md"), "---\ndescription: old\n---\nOld lint.\n")
	writeFile(t, filepath.Join(dir, ".opencode", "commands", "lint.md"), "---\ndescription: new\n---\nNew lint.\n")

	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(dir, "agents", "planner.md")); !strings.Contains(got, "Plan the work.") {
		t.Errorf("agents/planner.md = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "commands", "test.md")); !strings.Contains(got, "Run the test suite.") {
		t.Errorf("commands/test.md = %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "commands", "lint.md")); !strings.Contains(got, "New lint.") {
		t.Errorf("commands/lint.md = %q, want the plural folder's copy", got)
	}
}

// Cursor reads its MCP file as JSONC, so import does too.
func TestImportFromCursor_ReadsMCPFileWithComments(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".cursor", "mcp.json"), "{\n  // team server\n  \"mcpServers\": {\"linear\": {\"url\": \"https://mcp.linear.app/sse\"},},\n}\n")

	if err := importFromCursor(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(dir, "mcps", "linear.yaml")); !strings.Contains(got, "https://mcp.linear.app/sse") {
		t.Errorf("mcps/linear.yaml = %q", got)
	}
}
