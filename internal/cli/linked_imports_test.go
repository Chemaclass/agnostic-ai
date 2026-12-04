package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// inlineImportProject is a project that inlines `@path` lines for
// targets, with docs/x.md linked to a file outside it.
func inlineImportProject(t *testing.T, targets string) (root, secret string) {
	t.Helper()
	root, secret = instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: ["+targets+"]\nsync:\n  resolve-imports: inline\n")
	testutil.SymlinkOrSkip(t, secret, filepath.Join(root, "docs", "x.md"))
	return root, secret
}

func TestSync_StopsOnAnInlinedImportLinkedOutOfTheProject(t *testing.T) {
	for _, tc := range []struct{ file, targets string }{
		{adapters.AgnosticEntryPointPath, "claude, codex"},
		{adapters.ProjectLocalEntryPointPath, "claude, codex"},
		{adapters.AgnosticEntryPointPath, "junie"},
	} {
		t.Run(tc.file+"/"+tc.targets, func(t *testing.T) {
			root, secret := inlineImportProject(t, tc.targets)
			if tc.file != adapters.AgnosticEntryPointPath {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			writeFile(t, filepath.Join(root, filepath.FromSlash(tc.file)), "Notes.\n\n@docs/x.md\n")

			assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, "docs/x.md", secret)
		})
	}
}

func TestSync_InlinesAnImportAboveTheProject(t *testing.T) {
	root, _ := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	conventions := filepath.Join(t.TempDir(), "CONVENTIONS.md")
	writeFile(t, conventions, "Shared conventions.\n")
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@"+relativeTo(t, filepath.Join(root, "x"), conventions)+"\n")

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with an import above the project: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "AGENTS.md")); err != nil || !strings.Contains(string(got), "Shared conventions.") {
		t.Errorf("AGENTS.md misses the imported text: %q, %v", got, err)
	}
}

func TestExplainInputs_SkipsAnInlinedImportLinkedOutOfTheProject(t *testing.T) {
	root, _ := inlineImportProject(t, "codex")
	writeFile(t, filepath.Join(root, "docs", "kept.md"), "Kept.\n")
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@docs/x.md\n@docs/kept.md\n")

	out, err := runCLI(t, "explain", "--inputs")
	if err != nil {
		t.Fatalf("explain --inputs: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if slices.Contains(lines, "docs/x.md") {
		t.Errorf("explain --inputs lists an import linked out of the project:\n%s", out)
	}
	if !slices.Contains(lines, "docs/kept.md") {
		t.Errorf("explain --inputs misses an import inside the project:\n%s", out)
	}
}
