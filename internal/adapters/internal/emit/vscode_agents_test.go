package emit

import (
	"runtime"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// VS Code chat reads only the native .github/copilot-instructions.md, so
// Copilot shares the root AGENTS.md body with VS Code only there (#4279).
func TestCopilotSharesRootAgents_OnlyAtTheNativePath(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
		want bool
	}{
		{"default path", "", true},
		{"native path set explicitly", ".github/copilot-instructions.md", true},
		{"native path, unclean spelling", "./.github/copilot-instructions.md", true},
		// The writer cleans with host rules: a backslash separates on
		// Windows and is a literal name character elsewhere.
		{"backslash spelling", `.github\copilot-instructions.md`, runtime.GOOS == "windows"},
		// A case-only spelling counts as moved on every filesystem.
		{"case-only spelling", ".github/Copilot-Instructions.md", false},
		{"override elsewhere", "COPILOT.md", false},
		{"override in .github", ".github/COPILOT.md", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{Targets: []string{"copilot", "codex"}}
			if tc.file != "" {
				cfg.Outputs = map[string]config.Output{"copilot": {File: tc.file}}
			}
			if got := CopilotSharesRootAgents(cfg); got != tc.want {
				t.Errorf("CopilotSharesRootAgents = %v, want %v", got, tc.want)
			}
		})
	}
}
