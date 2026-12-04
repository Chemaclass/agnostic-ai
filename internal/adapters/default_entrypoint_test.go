package adapters

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

type declaringEntryPointAdapter struct{ Adapter }

func (declaringEntryPointAdapter) DefaultEntryPointPath() string { return "DECLARED.md" }

func TestEntryPointPath_UsesRegisteredAdapterDeclaration(t *testing.T) {
	const target = "qwen"
	original := registry[target]
	registry[target] = declaringEntryPointAdapter{original}
	t.Cleanup(func() { registry[target] = original })

	if got := EntryPointPath(nil, target); got != "DECLARED.md" {
		t.Errorf("default path = %q, want DECLARED.md", got)
	}
	if paths := ConventionalEntryPointPaths(); !slices.Contains(paths, "DECLARED.md") || slices.Contains(paths, "QWEN.md") {
		t.Errorf("conventional paths did not use the declaration: %v", paths)
	}
	if got := RootInstructionsPath(nil, target); got != "DECLARED.md" {
		t.Errorf("root reader path = %q, want DECLARED.md", got)
	}

	cfg := &config.Config{Outputs: map[string]config.Output{target: {File: "./DECLARED.md"}}}
	if got := EntryPointPath(cfg, target); got != "./DECLARED.md" {
		t.Errorf("overridden path = %q, want ./DECLARED.md", got)
	}
	if got := RootInstructionsPath(cfg, target); got != "" {
		t.Errorf("root reader accepted an alternate spelling: %q", got)
	}
}

func TestConventionalEntryPointPaths_ListsBuiltInDefaults(t *testing.T) {
	want := []string{
		".agents/AGENTS.md", ".github/copilot-instructions.md", ".kimi-code/AGENTS.md", ".rules",
		"AGENTS.md", "CLAUDE.md", "CODEBUDDY.md", "CONVENTIONS.md", "GEMINI.md", "QWEN.md",
	}
	if got := ConventionalEntryPointPaths(); !slices.Equal(got, want) {
		t.Errorf("conventional paths = %v, want %v", got, want)
	}
	var withoutDefault []string
	for _, target := range Names() {
		if EntryPointPath(nil, target) == "" {
			withoutDefault = append(withoutDefault, target)
		}
	}
	if want := []string{"continue", "cursor", "ellipsis", "grok"}; !slices.Equal(withoutDefault, want) {
		t.Errorf("targets without a default = %v, want %v", withoutDefault, want)
	}
}

func TestEntryPointPathSnapshot(t *testing.T) {
	path := filepath.Join("internal", "emit", "entry_point_paths.txt")
	var snapshot strings.Builder
	snapshot.WriteString("# Generated from adapter declarations by TestEntryPointPathSnapshot.\n")
	for _, target := range Names() {
		if file := EntryPointPath(nil, target); file != "" {
			snapshot.WriteString(target + "\t" + file + "\n")
		}
	}
	want := snapshot.String()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s differs from adapter declarations. Run UPDATE_GOLDEN=1 go test ./internal/adapters -run '^%s$' from the repository root", path, t.Name())
	}
}
