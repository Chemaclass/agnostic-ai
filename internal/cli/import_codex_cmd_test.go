package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportCmd_CodexRoutes(t *testing.T) {
	dir := t.TempDir()
	writeMinimalConfig(t, dir, ".agnostic-ai")
	writeFile(t, filepath.Join(dir, "src", "AGENTS.md"), "## routed\n\nbody\n")
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "codex"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "rules", "src.md")); err != nil {
		t.Error("expected .agnostic-ai/rules/src.md after import codex")
	}
}

func names(entries []os.DirEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

// The root AGENTS.md is the shared instructions: it lands in
// AGNOSTIC_AI.md only, so sync writes each of its lines once.
func TestImport_CodexRootAgentsMdFeedsOnlyTheSharedInstructions(t *testing.T) {
	for _, shred := range []string{"true", "false"} {
		t.Run("shred="+shred, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
				"version: 1\ntargets: [codex]\nimport:\n  codex:\n    shred: "+shred+"\n")
			writeFile(t, filepath.Join(dir, "AGENTS.md"), "# Project\n\n## Style\n\nNo semicolons.\n\n## Tests\n\nRun vitest.\n")
			writeFile(t, filepath.Join(dir, "services/api/AGENTS.md"), "# API\n\nUse integer minor units.\n")

			if _, err := runCLI(t, "import", "codex"); err != nil {
				t.Fatalf("import: %v", err)
			}
			rules := names(mustReadDir(t, filepath.Join(dir, ".agnostic-ai/rules")))
			if len(rules) != 1 || rules[0] != "api.md" {
				t.Errorf("rules = %v, want only the nested file's api.md", rules)
			}
			if err := os.Remove(filepath.Join(dir, "AGENTS.md")); err != nil {
				t.Fatal(err)
			}
			if _, err := runCLI(t, "sync"); err != nil {
				t.Fatalf("sync: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(data), "No semicolons."); got != 1 {
				t.Errorf("synced AGENTS.md holds the root text %d times, want once:\n%s", got, data)
			}
		})
	}
}

func mustReadDir(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// A hand-written environment_id survives import, sync, and sync --check,
// and lint accepts the field it writes (#2976).
func TestImportCodex_EnvironmentIDRoundTripsThroughSync(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(dir, ".codex/config.toml"), "[mcp_servers.fs]\ncommand = \"npx\"\nenvironment_id = \"devbox\"\n")

	if out, err := runCLI(t, "import", "codex"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".codex/config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[mcp_servers.fs]\ncommand = \"npx\"\nenvironment_id = \"devbox\"\n") {
		t.Errorf("synced config.toml lost environment_id:\n%s", data)
	}
	if out, err := runCLI(t, "sync", "--check", "--gitignore=off"); err != nil {
		t.Errorf("sync --check: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "lint"); err != nil || strings.Contains(out, "LINT0") {
		t.Errorf("lint: %v\n%s", err, out)
	}
}
