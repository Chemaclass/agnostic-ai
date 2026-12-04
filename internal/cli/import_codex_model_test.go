package cli

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestImportFromCodex_ScopesAgentModelToCodex(t *testing.T) {
	cases := []struct {
		name        string
		claudeModel string
		want        map[string]any
	}{
		{"claude has no model", "", map[string]any{"codex": "gpt-5.5"}},
		{"claude model alias", "model: sonnet\n", map[string]any{"claude": "sonnet", "codex": "gpt-5.5"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ".claude", "agents", "reviewer.md"),
				"---\nname: reviewer\ndescription: Reviews diffs.\n"+c.claudeModel+"---\n\nReview.\n")
			writeFile(t, filepath.Join(dir, ".codex", "agents", "reviewer.toml"),
				"name = \"reviewer\"\ndescription = \"Reviews diffs.\"\nmodel = \"gpt-5.5\"\ndeveloper_instructions = \"Review.\"\n")
			if err := importFromClaude(dir, rootSources(), defaultClaudeLayout()); err != nil {
				t.Fatal(err)
			}
			priorTarget := importScopeTarget
			t.Cleanup(func() { importScopeTarget = priorTarget })
			importScopeTarget = "codex"
			if err := importFromCodex(dir, rootSources()); err != nil {
				t.Fatal(err)
			}
			fm := agentFrontmatter(t, filepath.Join(dir, "agents", "reviewer.md"))
			if !reflect.DeepEqual(fm["model"], c.want) {
				t.Errorf("model = %#v, want %#v", fm["model"], c.want)
			}
			if xcodex, _ := fm["x-codex"].(map[string]any); xcodex != nil {
				if _, set := xcodex["model"]; set {
					t.Errorf("x-codex.model must stay unset: %#v", xcodex)
				}
			}
		})
	}
}

func TestImportFromCodex_ScopesNewAgentModelToCodex(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".codex", "agents", "reviewer.toml"),
		"name = \"reviewer\"\ndescription = \"Reviews diffs.\"\nmodel = \"gpt-5.5\"\ndeveloper_instructions = \"Review.\"\n")
	if err := importFromCodex(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	fm := agentFrontmatter(t, filepath.Join(dir, "agents", "reviewer.md"))
	if want := map[string]any{"codex": "gpt-5.5"}; !reflect.DeepEqual(fm["model"], want) {
		t.Errorf("model = %#v, want %#v", fm["model"], want)
	}
}

func TestMergeCodexAgentIntoExisting_Model(t *testing.T) {
	cases := []struct {
		name, existing string
		wantModel      any
		wantXCodex     any
	}{
		{"per-target map with codex follows the native model", "model: {claude: opus, codex: gpt-5}\n", map[string]any{"claude": "opus", "codex": "gpt-5.5"}, nil},
		{"per-target map with default adds codex", "model: {default: gpt-5}\n", map[string]any{"default": "gpt-5", "codex": "gpt-5.5"}, nil},
		{"shared value other tools read", "model: sonnet\n", map[string]any{"default": "sonnet", "codex": "gpt-5.5"}, nil},
		{"shared value that matches", "model: gpt-5.5\n", "gpt-5.5", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			priorTarget, priorCfg := importScopeTarget, importHookConfig
			t.Cleanup(func() { importScopeTarget, importHookConfig = priorTarget, priorCfg })
			importScopeTarget, importHookConfig = "codex", &config.Config{Targets: []string{"claude", "codex"}}
			existing := "---\nname: reviewer\n" + c.existing + "---\n\nReview.\n"
			out, err := mergeCodexAgentIntoExisting(existing, filepath.Join(".agnostic-ai", "agents", "reviewer.md"), "reviewer", map[string]any{"model": "gpt-5.5"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			fm := parseAgentFrontmatter(t, out)
			if !reflect.DeepEqual(fm["model"], c.wantModel) {
				t.Errorf("model = %#v, want %#v", fm["model"], c.wantModel)
			}
			xcodex, _ := fm["x-codex"].(map[string]any)
			if got := xcodex["model"]; !reflect.DeepEqual(got, c.wantXCodex) {
				t.Errorf("x-codex.model = %#v, want %#v", got, c.wantXCodex)
			}
		})
	}
}

func TestMergeCodexAgentIntoExisting_KeepsMarkdownOpeningBlock(t *testing.T) {
	doc := map[string]any{"description": "Codex", "developer_instructions": "Codex body.\n"}
	for _, block := range []string{"# Heading", "null", "Opening paragraph."} {
		t.Run(block, func(t *testing.T) {
			original := "\U0000FEFF---\n" + block + "\n---\nClaude body.\n"
			got, err := mergeCodexAgentIntoExisting(original, "agents/reviewer.md", "reviewer", doc, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got != original {
				t.Errorf("got %q, want unchanged %q", got, original)
			}
		})
	}
}

func TestMergeCodexAgentIntoExisting_PreservesDocumentFraming(t *testing.T) {
	const original = "\U0000FEFF\r\n---\r\nname: reviewer\r\n---\r\nReview.\r\n"
	const want = "\U0000FEFF\r\n---\r\nname: reviewer\r\ndescription: Code review\r\n---\r\nReview.\r\n"
	doc := map[string]any{"description": "Code review", "developer_instructions": "Review."}
	got, err := mergeCodexAgentIntoExisting(original, "agents/reviewer.md", "reviewer", doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func agentFrontmatter(t *testing.T, path string) map[string]any {
	t.Helper()
	return parseAgentFrontmatter(t, readFile(t, path))
}

func parseAgentFrontmatter(t *testing.T, doc string) map[string]any {
	t.Helper()
	rest, ok := strings.CutPrefix(doc, "---\n")
	if !ok {
		t.Fatalf("no frontmatter:\n%s", doc)
	}
	front, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		t.Fatalf("unterminated frontmatter:\n%s", doc)
	}
	fm := map[string]any{}
	if err := yaml.Unmarshal([]byte(front), &fm); err != nil {
		t.Fatal(err)
	}
	return fm
}

func TestMergeCodexAgentIntoExisting_ScopedCodexModel(t *testing.T) {
	cases := []struct {
		name, existing string
		doc            map[string]any
		want           string
	}{
		{"a model shown again clears the delete marker", "x-codex:\n    model: null\n", map[string]any{"model": "gpt-5.5", "developer_instructions": "Review."}, "---\nname: reviewer\nmodel:\n    codex: gpt-5.5\n---\n\nReview.\n"},
		{"a scoped model sync wrote stays the only one", "x-codex:\n    model: gpt-5.5\n", map[string]any{"model": "gpt-5.5", "developer_instructions": "Review."}, "---\nname: reviewer\nx-codex:\n    model: gpt-5.5\n---\n\nReview.\n"},
		{"a TOML without a model keeps the model in place", "model: sonnet\ntarget: claude\n", map[string]any{"developer_instructions": "Review."}, "---\nname: reviewer\nmodel: sonnet\ntarget: claude\n---\n\nReview.\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			priorTarget, priorCfg := importScopeTarget, importHookConfig
			t.Cleanup(func() { importScopeTarget, importHookConfig = priorTarget, priorCfg })
			importScopeTarget, importHookConfig = "codex", &config.Config{Targets: []string{"claude", "codex"}}
			existing := "---\nname: reviewer\n" + c.existing + "---\n\nReview.\n"
			got, err := mergeCodexAgentIntoExisting(existing, filepath.Join(".agnostic-ai", "agents", "reviewer.md"), "reviewer", c.doc, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
