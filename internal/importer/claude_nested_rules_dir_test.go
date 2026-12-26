package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportFromClaude_NestedRulesDirKeepsItsPatternsUnderItsDirectory(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	buf, importOut := newImportTestOutput()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".claude", "rules", "go.md"), "root go\n")
	writeFile(t, filepath.Join(dir, "api", ".claude", "rules", "go.md"), "---\npaths: [\"**/*.go\", \"/cmd/*.go\"]\n---\n\napi go\n")
	writeFile(t, filepath.Join(dir, "api", ".claude", "rules", "web", "style.md"), "api style\n")

	im := newImporterForTest(importOut)
	for range 2 {
		if err := im.ImportFromClaude(dir, rootSources(), DefaultClaudeLayout()); err != nil {
			t.Fatalf("import: %v", err)
		}
	}

	for path, want := range map[string]string{
		"go.md":     "root go\n",
		"api-go.md": "---\nname: api-go\npaths: [\"api/**/*.go\", \"api/cmd/*.go\"]\n---\n\napi go\n",
		"style.md":  "---\nname: style\nscope: api\n---\n\napi style\n",
	} {
		if got := readFile(t, filepath.Join(dir, "rules", path)); got != want {
			t.Errorf("rules/%s = %q, want %q", path, got, want)
		}
	}
	if entries := mustReadDir(t, filepath.Join(dir, "rules")); len(entries) != 3 {
		t.Errorf("want 3 rules, got %d", len(entries))
	}
	for _, want := range []string{"delete api/.claude/rules/go.md", "delete api/.claude/rules/web/style.md"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("summary should say %q, got:\n%s", want, buf.String())
		}
	}
}

func TestImportFromClaude_NestedRulesDirAloneIsImported(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "services", "api", ".claude", "rules", "go.md"), "api go\n")
	writeFile(t, filepath.Join(dir, ".claude", "worktrees", "w", "api", ".claude", "rules", "copy.md"), "copy\n")
	writeFile(t, filepath.Join(dir, "clone", ".git", "HEAD"), "ref: refs/heads/main\n")
	writeFile(t, filepath.Join(dir, "clone", ".claude", "rules", "other.md"), "other project\n")

	if err := importFromClaude(dir, rootSources(), DefaultClaudeLayout()); err != nil {
		t.Fatalf("import: %v", err)
	}

	want := "---\nname: go\nscope: services/api\n---\n\napi go\n"
	if got := readFile(t, filepath.Join(dir, "rules", "go.md")); got != want {
		t.Errorf("rules/go.md = %q, want %q", got, want)
	}
	if entries := mustReadDir(t, filepath.Join(dir, "rules")); len(entries) != 1 {
		t.Errorf("want only rules/go.md, got %d files", len(entries))
	}
}
