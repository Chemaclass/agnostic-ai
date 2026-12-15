package importer

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func strongTier() map[string]config.ModelTier {
	return map[string]config.ModelTier{"strong": {
		Models: map[string]string{"claude": "opus", "codex": "gpt-5.5"},
		Effort: map[string]any{"claude": "xhigh", "codex": "high"},
	}}
}

func TestMergeCodexAgentIntoExisting_KeepsATierThatMatches(t *testing.T) {
	im := (Importer{}).WithSourceScope(ImportSourceScope{Target: "codex", Config: &config.Config{Targets: []string{"claude", "codex"}, Models: strongTier()}})
	existing := "---\nname: reviewer\nmodel: strong\n---\n\nReview.\n"
	doc := map[string]any{"model": "gpt-5.5", "model_reasoning_effort": "high"}
	out, err := im.mergeCodexAgentIntoExisting(existing, filepath.Join(".agnostic-ai", "agents", "reviewer.md"), "reviewer", doc, strongTier())
	if err != nil {
		t.Fatal(err)
	}
	fm := parseAgentFrontmatter(t, out)
	if fm["model"] != "strong" {
		t.Errorf("model = %#v, want the tier name", fm["model"])
	}
	if _, set := fm["x-codex"]; set {
		t.Errorf("a Codex value the tier gives must not pin Codex: %#v", fm["x-codex"])
	}

	out, err = im.mergeCodexAgentIntoExisting(existing, filepath.Join(".agnostic-ai", "agents", "reviewer.md"), "reviewer", map[string]any{"model": "o4-mini"}, strongTier())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"default": "strong", "codex": "o4-mini"}
	if got := parseAgentFrontmatter(t, out)["model"]; !reflect.DeepEqual(got, want) {
		t.Errorf("a Codex model that differs from the tier must still import as its own entry: %s", out)
	}
}

func TestImportFromClaude_KeepsATierThatMatches(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex]\nmodels:\n  strong: {claude: opus, codex: gpt-5.5, effort: {claude: xhigh}}\n")
	writeFile(t, filepath.Join(dir, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: d.\nmodel: strong\n---\n\nReview.\n")
	writeFile(t, filepath.Join(dir, "agents", "scout.md"), "---\nname: scout\ndescription: d.\nmodel: strong\n---\n\nScout.\n")
	writeFile(t, filepath.Join(dir, ".claude", "agents", "reviewer.md"), "---\nname: reviewer\ndescription: d.\nmodel: opus\neffort: xhigh\n---\n\nReview.\n")
	writeFile(t, filepath.Join(dir, ".claude", "agents", "scout.md"), "---\nname: scout\ndescription: d.\nmodel: haiku\n---\n\nScout.\n")
	if err := importFromClaude(dir, rootSources(), DefaultClaudeLayout()); err != nil {
		t.Fatal(err)
	}
	reviewer := readFile(t, filepath.Join(dir, "agents", "reviewer.md"))
	if !strings.Contains(reviewer, "model: strong\n") || strings.Contains(reviewer, "effort") {
		t.Errorf("a Claude model the tier gives must keep the tier:\n%s", reviewer)
	}
	if scout := readFile(t, filepath.Join(dir, "agents", "scout.md")); !strings.Contains(scout, "model: {claude: haiku}") {
		t.Errorf("a Claude model that differs from the tier must import:\n%s", scout)
	}
}
