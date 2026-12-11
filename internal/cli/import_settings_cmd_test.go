package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportAll_KeepsEachToolsSettings(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [copilot, gemini]\n")
	writeFile(t, filepath.Join(dir, ".github", "copilot-instructions.md"), "# Copilot\n")
	writeFile(t, filepath.Join(dir, "GEMINI.md"), "# Gemini\n")
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{"model":"copilot-model"}`)
	writeFile(t, filepath.Join(dir, ".gemini", "settings.json"), `{"model":{"name":"gemini-model"}}`)

	execCLI(t, "import", "all")

	for file, want := range map[string]string{"copilot.yaml": "copilot: copilot-model", "gemini.yaml": "gemini: gemini-model"} {
		got := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", file))
		if !strings.Contains(got, want) {
			t.Errorf("settings/%s must keep %q:\n%s", file, want, got)
		}
	}
}
