package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

// A rule sync inlined into a shared instructions file keeps its
// description and "Applies to:" globs through import, so it does not come
// back as a rule for the whole repository.
func TestImport_InlinedRuleKeepsDescriptionAndGlobs(t *testing.T) {
	t.Parallel()
	block := adapters.RulesStartMarker + "\n\n## Rules\n\n### go-only\n\n" +
		"<!-- source: .agnostic-ai/rules/go-only.md scope: 1 -->\nApplies to: `**/*.go`, `cmd/*.go`\n\n_Go only rule._\n\nUse gofmt.\n\n" +
		adapters.RulesEndMarker + "\n"
	for _, tc := range []struct {
		name, file string
		run        func(string) error
	}{
		{"gemini", geminiMainFile, func(dir string) error { return importFromGemini(dir, rootSources()) }},
		{"codex", "AGENTS.md", func(dir string) error { return importFromCodex(dir, rootSources()) }},
		{"aider", aiderMainFile, func(dir string) error { return importFromAider(dir, rootSources()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, tc.file), generatedEntry(block))
			if err := tc.run(dir); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "rules", "go-only.md"))
			if err != nil {
				t.Fatal(err)
			}
			got := string(data)
			for _, want := range []string{"description: Go only rule.", "globs: '**/*.go, cmd/*.go'", "Use gofmt."} {
				if !strings.Contains(got, want) {
					t.Errorf("go-only.md lacks %q:\n%s", want, got)
				}
			}
			if strings.Contains(got, "Applies to:") || strings.Contains(got, "scope:") || strings.Contains(got, "_Go only rule._") {
				t.Errorf("go-only.md kept sync's scope line, a scope or the italic description:\n%s", got)
			}
		})
	}
}
