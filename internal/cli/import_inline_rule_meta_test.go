package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// A rule sync inlined into a shared instructions file keeps its
// description and "Applies to:" globs through import, so it does not come
// back as a rule for the whole repository.
func TestImport_InlinedRuleKeepsDescriptionAndGlobs(t *testing.T) {
	t.Parallel()
	block := adapters.RulesStartMarker + "\n\n## Rules\n\n### go-only\n\n" +
		"<!-- source: .agnostic-ai/rules/go-only.md scope: 1 -->\nApplies to: `**/*.go`, `cmd/*.go`\n\n_Go only rule._\n\nUse gofmt.\n\n" +
		"### assets\n\n<!-- source: .agnostic-ai/rules/asset rules.md scope: 1 -->\nApplies to: `src/a,b/**`, `src/**/*.{js,ts}`\n\n_Check assets._\n\nCheck changed assets.\n\n" +
		adapters.RulesEndMarker + "\n"
	for _, tc := range []struct {
		name, file string
		run        func(string) error
	}{
		{"gemini", "GEMINI.md", func(dir string) error { return cmdImportFromGemini(dir, rootSources()) }},
		{"codex", "AGENTS.md", func(dir string) error { return cmdImportFromCodex(dir, rootSources()) }},
		{"aider", "CONVENTIONS.md", func(dir string) error { return cmdImportFromAider(dir, rootSources()) }},
		{"kimi", ".kimi-code/AGENTS.md", func(dir string) error {
			return importFromKimi(dir, rootSources(), &config.Config{})
		}},
		{"cursor", "AGENTS.md", func(dir string) error {
			cfg := &config.Config{Targets: []string{"codex", "cursor"}, Sources: rootSources()}
			return importInlinedEntryPointRules(dir, "cursor", cfg)
		}},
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
			_, goMeta, goBody, err := spec.SplitFrontmatter(data)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := spec.GlobList(goMeta["globs"]), []string{"**/*.go", "cmd/*.go"}; !slices.Equal(got, want) {
				t.Errorf("go-only.md globs = %q, want %q", got, want)
			}
			if goMeta["description"] != "Go only rule." || goMeta["scope"] != nil || strings.TrimSpace(goBody) != "Use gofmt." {
				t.Errorf("unexpected go-only.md metadata or body:\n%s", data)
			}
			assets, err := os.ReadFile(filepath.Join(dir, "rules", "assets.md"))
			if err != nil {
				t.Fatal(err)
			}
			_, meta, body, err := spec.SplitFrontmatter(assets)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := spec.GlobList(meta["globs"]), []string{"src/a,b/**", "src/**/*.{js,ts}"}; !slices.Equal(got, want) {
				t.Errorf("assets.md globs = %q, want %q", got, want)
			}
			if meta["description"] != "Check assets." || meta["scope"] != nil || strings.TrimSpace(body) != "Check changed assets." {
				t.Errorf("unexpected assets.md metadata or body:\n%s", assets)
			}
		})
	}
}
