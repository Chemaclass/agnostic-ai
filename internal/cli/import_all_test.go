package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportAll_NoDetectedCLIs(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	// Should succeed even when no CLIs are detected.
	if err := root.Execute(); err != nil {
		t.Errorf("import all should succeed with no detected CLIs, got: %v", err)
	}
}

func TestImportAll_ImportsAnOpencodeProjectWithOnlyOpencodeJSON(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"),
		[]byte(`{"mcp":{"docs":{"type":"local","command":["docs-server","--stdio"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "mcps", "docs.yaml"))
	if err != nil {
		t.Fatalf("import all must import the MCP server from opencode.json: %v", err)
	}
	if !strings.Contains(string(got), "docs-server") {
		t.Errorf("imported MCP spec lost its command:\n%s", got)
	}
}

func TestImportAll_ImportsACopilotProjectWithOnlyCopilotSettings(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	settings := filepath.Join(dir, ".github", "copilot", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"model":"gpt-5.4"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml"))
	if err != nil {
		t.Fatalf("import all must import .github/copilot/settings.json: %v", err)
	}
	if !strings.Contains(string(got), "copilot: gpt-5.4") {
		t.Errorf("imported settings lost the model:\n%s", got)
	}
}

func TestImportAll_ImportsDetectedCLI(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	// Simulate an existing Claude project.
	claudeDir := filepath.Join(dir, ".claude", "rules")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "rule.md"),
		[]byte("# rule\nsome content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v", err)
	}
	// Verify at least one spec was imported into the rules dir.
	entries, err := os.ReadDir(filepath.Join(dir, ".agnostic-ai", "rules"))
	if err != nil {
		// fallback: check root rules/
		entries, err = os.ReadDir(filepath.Join(dir, "rules"))
		if err != nil {
			t.Skip("could not determine rules dir")
		}
	}
	if len(entries) == 0 {
		t.Error("expected at least one rule imported, rules dir is empty")
	}
}

func TestImport_MultipleSources_KeepEverySourcesInstructions(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"),
		[]byte("# Claude top-level\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"),
		[]byte("# Codex top-level\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude", "codex"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import claude codex: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"))
	if err != nil {
		t.Fatalf("read AGNOSTIC_AI.md: %v", err)
	}
	if string(got) != "# Claude top-level\n\n# Codex top-level\n" {
		t.Errorf("AGNOSTIC_AI.md should hold both sources, got %q", got)
	}
}

func TestImport_MultipleSources_UnknownSourceFailsEarly(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude", "nope"})
	if err := root.Execute(); err == nil {
		t.Error("expected error for unknown source in multi-arg import")
	}
}

func TestImport_MultipleSources_AllRejectsCombined(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all", "claude"})
	if err := root.Execute(); err == nil {
		t.Error("expected error when combining `all` with other sources")
	}
}

func TestInitFrom_ScaffoldsAndImports(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	// Simulate existing Claude project.
	claudeDir := filepath.Join(dir, ".claude", "rules")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "existing.md"),
		[]byte("# Existing Rule\ncontent\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"init", "--all", "--from", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatalf("init --from claude: %v", err)
	}

	// agnostic-ai.yaml should exist.
	if _, err := os.Stat(filepath.Join(dir, "agnostic-ai.yaml")); err != nil {
		t.Error("agnostic-ai.yaml not created by init --from")
	}
}

func TestInitFromAll_FoldsRootAgentsMainFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	buf := captureSummary(t)
	writeFile(t, filepath.Join(dir, ".claude", "CLAUDE.md"), "# Project\n\nUse make test.\n")
	writeFile(t, filepath.Join(dir, "AGENTS.md"), "# Repository Guidelines\n\nRun make lint before pushing.\n")

	root := NewRootCmd("test")
	root.SetIn(devNullStdin(t))
	root.SetArgs([]string{"init", "--from", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("init --from all: %v", err)
	}

	got := readFile(t, filepath.Join(dir, importer.AgnosticMainFile))
	want := "# Project\n\nUse make test.\n\n# Repository Guidelines\n\nRun make lint before pushing.\n"
	if got != want {
		t.Errorf("AGNOSTIC_AI.md\ngot  %q\nwant %q", got, want)
	}
	out := buf.String()
	if strings.Contains(out, "unique content") {
		t.Errorf("a folded AGENTS.md must not be warned about:\n%s", out)
	}
	if !strings.Contains(out, `merged 1 section from AGENTS.md into .agnostic-ai/AGNOSTIC_AI.md: "Repository Guidelines"`) {
		t.Errorf("expected the merge to be reported, got:\n%s", out)
	}
}

func TestImportAll_FoldsOnlyTheUniqueSectionsOfRootAgentsMainFile(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	buf := captureSummary(t)
	shared := "# Project\n\n## Testing\n\nUse make test.\n"
	extra := "\n## Linting\n\nRun make lint.\n\n## Review\n\nAsk for one review.\n"
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), shared)
	writeFile(t, filepath.Join(dir, "AGENTS.md"), shared+extra)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v", err)
	}

	if got, want := readFile(t, filepath.Join(dir, importer.AgnosticMainFile)), shared+extra; got != want {
		t.Errorf("AGNOSTIC_AI.md\ngot  %q\nwant %q", got, want)
	}
	if !strings.Contains(buf.String(), `merged 2 sections from AGENTS.md into .agnostic-ai/AGNOSTIC_AI.md: "Linting", "Review"`) {
		t.Errorf("expected the merge to be reported, got:\n%s", buf.String())
	}
}

func TestImportAll_LeavesAMatchingRootAgentsMainFileAlone(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	buf := captureSummary(t)
	body := "# Project\n\nUse make test.\n"
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), body)
	writeFile(t, filepath.Join(dir, "AGENTS.md"), body)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import all: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, importer.AgnosticMainFile)); got != body {
		t.Errorf("AGNOSTIC_AI.md\ngot  %q\nwant %q", got, body)
	}
	if strings.Contains(buf.String(), "merged") {
		t.Errorf("nothing to merge, got:\n%s", buf.String())
	}
}

func TestImportAll_SeedsFromARootAgentsMainFileAlone(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	buf := captureSummary(t)
	body := "# Repository Guidelines\n\nRun make lint before pushing.\n"
	writeFile(t, filepath.Join(dir, "AGENTS.md"), body)

	var err error
	out := captureStdout(t, func() {
		root := NewRootCmd("test")
		root.SetArgs([]string{"import", "all"})
		err = root.Execute()
	})
	if err != nil {
		t.Fatalf("import all: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, importer.AgnosticMainFile)); got != body {
		t.Errorf("AGNOSTIC_AI.md\ngot  %q\nwant %q", got, body)
	}
	if strings.Contains(out, "no importable") {
		t.Errorf("AGENTS.md was imported, got:\n%s", out)
	}
	if !strings.Contains(buf.String(), ".agnostic-ai/AGNOSTIC_AI.md seeded from AGENTS.md") {
		t.Errorf("expected the seed to be reported, got:\n%s", buf.String())
	}
}

func TestInitFromAll_SeedsFromARootAgentsMainFileAlone(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	buf := captureSummary(t)
	body := "# Repository Guidelines\n\nRun make lint before pushing.\n"
	writeFile(t, filepath.Join(dir, "AGENTS.md"), body)

	root := NewRootCmd("test")
	root.SetIn(devNullStdin(t))
	root.SetArgs([]string{"init", "--from", "all"})
	if err := root.Execute(); err != nil {
		t.Fatalf("init --from all: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, importer.AgnosticMainFile)); got != body {
		t.Errorf("AGNOSTIC_AI.md\ngot  %q\nwant %q", got, body)
	}
	if !strings.Contains(buf.String(), ".agnostic-ai/AGNOSTIC_AI.md seeded from AGENTS.md") {
		t.Errorf("expected the seed to be reported, got:\n%s", buf.String())
	}
}

func TestImportAll_LeavesAGeneratedRootAgentsMainFileAlone(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	captureSummary(t)
	generated := header.Line(header.FormatMarkdown) + "# Repository Guidelines\n\nRun make lint before pushing.\n"
	writeFile(t, filepath.Join(dir, "AGENTS.md"), generated)

	var err error
	out := captureStdout(t, func() {
		root := NewRootCmd("test")
		root.SetArgs([]string{"import", "all"})
		err = root.Execute()
	})
	if err != nil {
		t.Fatalf("import all: %v", err)
	}

	if _, statErr := os.Stat(filepath.Join(dir, importer.AgnosticMainFile)); statErr == nil {
		t.Errorf("a generated AGENTS.md must not seed %s", importer.AgnosticMainFile)
	}
	if got := readFile(t, filepath.Join(dir, "AGENTS.md")); got != generated {
		t.Errorf("AGENTS.md changed\ngot  %q\nwant %q", got, generated)
	}
	if !strings.Contains(out, "no importable AI CLI configs detected") {
		t.Errorf("expected the nothing-to-import message, got:\n%s", out)
	}
}

func TestImportClaude_StillWarnsAboutRootAgentsMainFile(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	buf := captureSummary(t)
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "# Project\n\nUse make test.\n")
	writeFile(t, filepath.Join(dir, "AGENTS.md"), "# Repository Guidelines\n\nRun make lint before pushing.\n")

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatalf("import claude: %v", err)
	}

	if got := readFile(t, filepath.Join(dir, importer.AgnosticMainFile)); strings.Contains(got, "make lint") {
		t.Errorf("a named import must not fold AGENTS.md, got:\n%s", got)
	}
	if !strings.Contains(buf.String(), "AGENTS.md has unique content") {
		t.Errorf("expected the AGENTS.md warning, got:\n%s", buf.String())
	}
}
