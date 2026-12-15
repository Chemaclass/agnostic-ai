package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestImportFromClaude_SuggestsTiersForRepeatedModels(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"reviewer", "architect"} {
		writeFile(t, filepath.Join(dir, ".claude", "agents", name+".md"),
			"---\nname: "+name+"\ndescription: d.\nmodel: opus\n---\n\nBody.\n")
	}
	writeFile(t, filepath.Join(dir, ".claude", "agents", "scout.md"),
		"---\nname: scout\ndescription: d.\nmodel: haiku\n---\n\nBody.\n")
	summary, importOut := newImportTestOutput()
	if err := newImporterForTest(importOut).ImportFromClaude(dir, rootSources(), DefaultClaudeLayout()); err != nil {
		t.Fatal(err)
	}
	got := summary.String()
	if !strings.Contains(got, "2 agents set model opus") || !strings.Contains(got, "models: {<tier>: {claude: opus}}") {
		t.Errorf("no tier suggestion for repeated model:\n%s", got)
	}
	if strings.Contains(got, "model haiku") {
		t.Errorf("a model one agent uses needs no tier:\n%s", got)
	}
}

func TestImportFromClaude_KeepsBracketedAliasesValidYAML(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"reviewer", "architect"} {
		writeFile(t, filepath.Join(dir, ".claude", "agents", name+".md"),
			"---\nname: "+name+"\ndescription: d.\nmodel: opus[1m]\n---\n\nBody.\n")
	}
	summary, importOut := newImportTestOutput()
	if err := newImporterForTest(importOut).ImportFromClaude(dir, rootSources(), DefaultClaudeLayout()); err != nil {
		t.Fatal(err)
	}
	spec := readFile(t, filepath.Join(dir, "agents", "reviewer.md"))
	if !strings.Contains(spec, "model:\n  claude: opus[1m]\n") {
		t.Errorf("opus[1m] should import scoped to claude:\n%s", spec)
	}
	hint := `models: {<tier>: {claude: "opus[1m]"}}`
	if !strings.Contains(summary.String(), hint) {
		t.Fatalf("missing quoted tier hint %q:\n%s", hint, summary)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(strings.TrimPrefix(hint, "models: ")), &parsed); err != nil {
		t.Errorf("the hint must parse as YAML: %v", err)
	}
}
