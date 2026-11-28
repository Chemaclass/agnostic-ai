package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A Markdown spec saved with Windows line endings loads, so migrate must
// rewrite it too, and keep those line endings.
func TestMigrate_RewritesAMarkdownSpecWithWindowsLineEndings(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	agent := filepath.Join(dir, ".agnostic-ai", "agents", "explorer.md")
	writeFile(t, agent, "---\r\nname: explorer\r\ndescription: Maps the codebase.\r\ntools: [Read, Bash]\r\n---\r\n\r\nList files.\r\n")

	out, err := runCLI(t, "migrate", "--only", "capabilities")
	if err != nil {
		t.Fatalf("migrate: %v\n%s", err, out)
	}
	if strings.Contains(out, "no frontmatter") {
		t.Errorf("the file has frontmatter:\n%s", out)
	}
	got, err := os.ReadFile(agent)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if strings.Contains(text, "tools:") || !strings.Contains(text, "can:") {
		t.Errorf("tools must become can:\n%q", text)
	}
	if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") || strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\r") {
		t.Errorf("every line must keep its Windows ending:\n%q", text)
	}
	if !strings.HasSuffix(text, "---\r\n\r\nList files.\r\n") {
		t.Errorf("the body must stay as written:\n%q", text)
	}
}
