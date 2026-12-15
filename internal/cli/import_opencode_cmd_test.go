package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A hand-written AGENTS.md imports as the shared body alone, so sync
// writes each section once. Slicing it into rules too wrote every
// section a second time, in the rules block.
func TestImportThenSync_HandWrittenEntryPointWritesEachSectionOnce(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	captureLogOut(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [opencode]\n")
	writeFile(t, "AGENTS.md", "# Project\n\n## Branch names\n\nUse short branch names.\n")
	for _, args := range [][]string{{"import", "opencode"}, {"sync"}} {
		root := NewRootCmd("test")
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if n := strings.Count(readFile(t, "AGENTS.md"), "Use short branch names."); n != 1 {
		t.Errorf("section written %d times, want once:\n%s", n, readFile(t, "AGENTS.md"))
	}
}

// TestImportOpencode_MCPOAuthFalseSurvivesSync: an OpenCode-only key such
// as `oauth: false` goes under x-opencode, which sync writes back, so
// OpenCode does not start the OAuth flow again after a round trip.
func TestImportOpencode_MCPOAuthFalseSurvivesSync(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\n")
	writeFile(t, filepath.Join(dir, importer.OpencodeMCPFile),
		`{"mcp":{"gh":{"type":"remote","url":"https://example.com/mcp","oauth":false,"timeout":5000}}}`)

	execCLI(t, "import", "opencode")
	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"))
	if !strings.Contains(spec, "x-opencode:\n    oauth: false") || !strings.Contains(spec, "\ntimeout: 5000") {
		t.Errorf("oauth must sit under x-opencode and timeout stay portable:\n%s", spec)
	}

	execCLI(t, "sync")
	first := readFile(t, filepath.Join(dir, importer.OpencodeMCPFile))
	if !strings.Contains(first, `"oauth": false`) || !strings.Contains(first, `"timeout": 5000`) {
		t.Fatalf("sync must write oauth and timeout back:\n%s", first)
	}
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")
	if got := readFile(t, filepath.Join(dir, importer.OpencodeMCPFile)); got != first {
		t.Errorf("second round trip changed the file:\n%s\nwant\n%s", got, first)
	}
	execCLI(t, "sync", "--check")
}

// TestImportOpencode_MCPOAuthSecretIsLeftOut: an `oauth` that holds a
// literal client secret has no reference form, so the server is left
// out with a warning instead of reaching a committed spec.
func TestImportOpencode_MCPOAuthSecretIsLeftOut(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\n")
	writeFile(t, filepath.Join(dir, importer.OpencodeMCPFile),
		`{"mcp":{"gh":{"type":"remote","url":"https://example.com/mcp","oauth":{"clientId":"app","clientSecret":"sk-live-9f8e7d6c5b4a39281706f5e4d3c2b1a0"}},"docs":{"type":"remote","url":"https://example.com/docs"}}}`)

	execCLI(t, "import", "opencode")
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml")); !os.IsNotExist(err) {
		t.Errorf("a server whose oauth holds a secret must be left out: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "mcps", "docs.yaml")); err != nil {
		t.Errorf("other servers still import: %v", err)
	}
}

func TestImportOpencode_MCPOAuthEnvReferenceSurvivesSync(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\n")
	native := `{"mcp":{"gh":{"type":"remote","url":"https://example.com/mcp","oauth":{"clientId":"app","clientSecret":"{env:GH_SECRET}"}}}}`
	writeFile(t, filepath.Join(dir, importer.OpencodeMCPFile), native)
	execCLI(t, "import", "opencode")
	imported := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"))
	if !strings.Contains(imported, "x-opencode:") || !strings.Contains(imported, "{env:GH_SECRET}") {
		t.Errorf("native reference lost from spec:\n%s", imported)
	}
	if err := os.Remove(filepath.Join(dir, importer.OpencodeMCPFile)); err != nil {
		t.Fatal(err)
	}
	execCLI(t, "sync")
	first := readFile(t, filepath.Join(dir, importer.OpencodeMCPFile))
	if !strings.Contains(first, `"clientSecret": "{env:GH_SECRET}"`) {
		t.Errorf("sync must restore the native reference:\n%s", first)
	}
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")
	if got := readFile(t, filepath.Join(dir, importer.OpencodeMCPFile)); got != first {
		t.Errorf("second round trip changed server:\n%s\nwant\n%s", got, first)
	}
	execCLI(t, "sync", "--check")
}

func TestImportOpencode_MCPRejectsOAuthReferencesWithLiteralText(t *testing.T) {
	for _, value := range []string{"{env:GH_SECRET}-literal", "{env:GH_SECRET}{file:secret.txt}", "{env:GH-SECRET}"} {
		t.Run(value, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\n")
			writeFile(t, filepath.Join(dir, importer.OpencodeMCPFile), `{"mcp":{"gh":{"type":"remote","url":"https://example.com/mcp","oauth":{"clientSecret":"`+value+`"}}}}`)
			execCLI(t, "import", "opencode")
			if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml")); !os.IsNotExist(err) {
				t.Errorf("unsafe reference imported: %v", err)
			}
		})
	}
}

func TestImportFromOpencode_KeepsReferencesToGeneratedMode(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\nbuiltins: []\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/agents/test.md"), "---\ndescription: Original\n---\nReview.\n")
	execCLI(t, "sync")
	native := filepath.Join(dir, ".opencode/agents/test.md")
	writeFile(t, native, "---\nmode: &role subagent\ndescription: *role\n---\nReview.\n")
	execCLI(t, "import", "opencode", "--overwrite")
	execCLI(t, "sync")
	meta := agentFrontmatter(t, native)
	if meta["mode"] != "subagent" || meta["description"] != "subagent" {
		t.Errorf("lost mode or aliased description: %#v", meta)
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
}

func TestImportFromOpencode_KeepsPrefixedSpecSharedModeOnNativeDeletion(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\nbuiltins: []\n")
	src := filepath.Join(dir, ".agnostic-ai/agents/test.md")
	writeFile(t, src, "\U0000FEFF\n---\nmode: all\nx-opencode: {mode: subagent}\ndescription: Original\n---\nReview.\n")
	execCLI(t, "sync")
	native := filepath.Join(dir, ".opencode/agents/test.md")
	writeFile(t, native, "---\ndescription: Original\n---\nReview.\n")
	execCLI(t, "import", "opencode", "--overwrite")
	meta := agentFrontmatter(t, src)
	scope, _ := meta["x-opencode"].(map[string]any)
	if mode, ok := scope["mode"]; !ok || mode != nil || meta["mode"] != "all" {
		t.Errorf("want shared mode all and a scoped delete marker, got %#v", meta)
	}
	execCLI(t, "sync")
	if _, ok := agentFrontmatter(t, native)["mode"]; ok {
		t.Error("sync restored deleted native mode")
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
}

func TestImportFromOpencode_OmittedModeKeepsAliasedPatternOrder(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [opencode]\nbuiltins: []\n")
	native := filepath.Join(dir, ".opencode/agents/test.md")
	writeFile(t, native, "---\ndescription: Review.\npermission:\n  read: &patterns {zebra: ask, apple: ask}\n  edit: *patterns\n---\nReview.\n")
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")
	doc := readFile(t, native)
	if !strings.Contains(doc, "edit:\n    zebra: ask\n    apple: ask") {
		t.Errorf("lost order of aliased patterns:\n%s", doc)
	}
	execCLI(t, "sync", "--check")
}

func agentFrontmatter(t *testing.T, path string) map[string]any {
	t.Helper()
	return parseAgentFrontmatter(t, readFile(t, path))
}

func parseAgentFrontmatter(t *testing.T, doc string) map[string]any {
	t.Helper()
	return testutil.ParseAgentFrontmatter(t, doc)
}
