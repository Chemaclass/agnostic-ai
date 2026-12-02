package emit_test

import (
	"slices"
	"testing"

	_ "github.com/chemaclass/agnostic-ai/internal/adapters" // Register scope capabilities in the test binary.
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestScopeDocumentReaders_UsesAdapterDeclarations(t *testing.T) {
	cfg := &config.Config{
		Targets: []string{"windsurf", "gemini", "codex", "kimi", "claude", "cursor", "copilot", "kiro", "goose"},
		Outputs: map[string]config.Output{"kimi": {File: ".kimi-code/AGENTS.md"}},
	}
	for _, tt := range []struct {
		name, doc string
		want      []string
	}{
		{"shared", "AGENTS.md", []string{"codex", "copilot", "cursor", "goose", "windsurf"}},
		{"nested Kimi", ".kimi-code/AGENTS.md", []string{"codex", "kimi"}},
		{"empty", "", []string{"claude", "codex", "copilot", "cursor", "kiro", "windsurf"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := emit.ScopeDocumentReaders(cfg, "codex", tt.doc); !slices.Equal(got, tt.want) {
				t.Errorf("readers of %q = %v, want %v", tt.doc, got, tt.want)
			}
		})
	}
}
