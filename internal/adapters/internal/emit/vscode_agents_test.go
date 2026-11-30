package emit

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A case-only spelling names the native file only where each directory
// holding a differing component folds case.
func TestSameVSCodeCopilotPath_ProbesTheDirectoryOfEachDifferingComponent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		p       string
		folding []string
		want    bool
		probed  []string
	}{
		{"exact", ".github/copilot-instructions.md", nil, true, nil},
		{"file name, .github folds", ".github/Copilot-Instructions.md", []string{".github"}, true, []string{".github"}},
		{"file name, only the root folds", ".github/Copilot-Instructions.md", []string{"."}, false, []string{".github"}},
		{"directory name, root folds", ".GitHub/copilot-instructions.md", []string{"."}, true, []string{"."}},
		{"both, .GitHub does not fold", ".GitHub/Copilot-Instructions.md", []string{"."}, false, []string{".", ".GitHub"}},
		{"other file", ".github/COPILOT.md", []string{".", ".github"}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var probed []string
			folds := func(dir string) bool {
				probed = append(probed, filepath.ToSlash(dir))
				return slices.Contains(tc.folding, filepath.ToSlash(dir))
			}
			if got := sameVSCodeCopilotPath(tc.p, folds); got != tc.want {
				t.Errorf("sameVSCodeCopilotPath(%q) = %v, want %v", tc.p, got, tc.want)
			}
			if !slices.Equal(probed, tc.probed) {
				t.Errorf("probed %q, want %q", probed, tc.probed)
			}
		})
	}
}

// The probe reads the directory and writes nothing. A missing or empty
// directory cannot prove it folds case.
func TestDirFoldsCase_ProbesAnEntryOfTheDirectory(t *testing.T) {
	dir := t.TempDir()
	if dirFoldsCase(filepath.Join(dir, "missing")) {
		t.Error("a missing directory folds case")
	}
	if dirFoldsCase(dir) {
		t.Error("an empty directory folds case")
	}
	if err := os.WriteFile(filepath.Join(dir, "probe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(dir, "PROBE"))
	if got, want := dirFoldsCase(dir), err == nil; got != want {
		t.Errorf("dirFoldsCase = %v, want %v", got, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the probe wrote into the directory: %v", entries)
	}
}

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
