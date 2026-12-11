package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil/importtest"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportCmd_UnknownSourceRejected(t *testing.T) {
	dir := t.TempDir()
	writeMinimalConfig(t, dir, ".agnostic-ai")
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "nonesuch"})
	if err := root.Execute(); err == nil {
		t.Error("expected error for unknown source")
	}
}

func TestImportCmd_RequiresConfig(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude"})
	if err := root.Execute(); err == nil {
		t.Error("expected error when agnostic-ai.yaml missing")
	}
}

func TestImportCmd_ClaudeWritesIntoConfiguredSources(t *testing.T) {
	dir := t.TempDir()
	writeMinimalConfig(t, dir, ".agnostic-ai")
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), generatedEntry("## r1\n\nbody\n"))
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "rules", "r1.md")); err != nil {
		t.Errorf("expected .agnostic-ai/rules/r1.md, got %v", err)
	}
}

// writeMinimalConfig drops a config that points sources at base/<kind>.
func writeMinimalConfig(t *testing.T, dir, base string) {
	t.Helper()
	cfg := "version: 1\n"
	if base != "" {
		cfg += "sources:\n"
		var cfgSb979 strings.Builder
		for _, k := range []string{"agents", "skills", "rules", "hooks", "mcps"} {
			cfgSb979.WriteString("  " + k + ": " + filepath.ToSlash(filepath.Join(base, k)) + "\n")
		}
		cfg += cfgSb979.String()
	}
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), cfg)
}

// importFixtureSource runs the importer dispatch with the fixture's output
// directory. The test can inspect the bytes before view reconciliation.
func importFixtureSource(root, target string, configureSources func(*config.Sources)) error {
	cfg, err := config.Load(root)
	if err != nil {
		return err
	}
	configureSources(&cfg.Sources)
	return runImportSource(newCLIImporter(defaultOutput()), root, target, cfg)
}

func TestImportFromClaude_ReadonlyAgentRoundTripKeepsOtherTargetsReadOnly(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor, codex]\n")
	agents := filepath.Join(dir, ".agnostic-ai", "agents")
	writeFile(t, filepath.Join(agents, "reviewer.md"), "---\nname: reviewer\ndescription: Reviews code.\nreadonly: true\n---\nReview code.\n")
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	if err := importFixtureSource(dir, "claude", func(sources *config.Sources) { sources.Agents = agents }); err != nil {
		t.Fatal(err)
	}
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		filepath.Join(agents, "reviewer.md"):                    "disallowedTools: Write, Edit, NotebookEdit",
		filepath.Join(dir, ".cursor", "agents", "reviewer.md"):  "readonly: true",
		filepath.Join(dir, ".codex", "agents", "reviewer.toml"): `sandbox_mode = "read-only"`,
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s lost %q after sync, import, sync:\n%s", path, want, data)
		}
	}
}

func TestImportFromClaude_ReadonlyOverridesSurviveSyncImportSync(t *testing.T) {
	cases := []struct {
		name, fields, edit, want, absent string
	}{
		{"target optout", "readonly: true\nx-claude: {readonly: false}\n", "", "readonly: false", "disallowedTools:"},
		{"merged target optout", "readonly: true\nx-cursor: &opts {readonly: false}\nx-claude: {<<: *opts}\n", "", "readonly: false", "disallowedTools:"},
		{"merged explicit readonly wins", "readonly: true\nx-cursor: &opts {readonly: false}\nx-claude: {<<: *opts, readonly: true}\n", "", "readonly: true", ""},
		{"merged sequence precedence", "readonly: true\nx-cursor: &first {readonly: false}\nx-codex: &second {readonly: true}\nx-claude: {<<: [*first, *second]}\n", "", "readonly: false", "disallowedTools:"},
		{"null optout", "readonly: true\nx-claude: {disallowedTools: null}\n", "", "disallowedTools: null", "disallowedTools:"},
		{"merged null optout", "readonly: false\nx-cursor: &opts {disallowedTools: null}\nx-claude: {<<: *opts}\n", "", "disallowedTools: null", "disallowedTools:"},
		{"aliased null optout", "readonly: true\nx-cursor: &opts {disallowedTools: null}\nx-claude: *opts\n", "", "disallowedTools: null", "disallowedTools:"},
		{"edited null optout", "readonly: true\nx-claude: {disallowedTools: null}\n", "disallowedTools: Bash\n", "disallowedTools: Bash", "disallowedTools: null"},
		{"target readonly", "x-claude: {readonly: true}\n", "", "readonly: true", ""},
		{"deleted target restrictions", "x-claude: {readonly: true}\n", "description: edited\n", "disallowedTools: null", "disallowedTools:"},
		{"edited fields", "readonly: true\nx-claude: {readonly: false, model: sonnet, tools: [Read]}\n", "model: haiku\ntools: [Bash]\ndisallowedTools: Edit\n", "readonly: false", "sonnet"},
		{"deleted translated tools", "readonly: true\n", "description: edited\n", "disallowedTools: null", "disallowedTools:"},
		{"deleted native fields", "x-claude: {model: sonnet, tools: [Read]}\n", "description: edited\n", "description: edited", "model:"},
		{"deleted native restrictions", "readonly: true\nx-claude: {disallowedTools: Bash}\n", "description: edited\n", "disallowedTools: null", "disallowedTools:"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := setupFixture(t)
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
			path := filepath.Join(dir, ".agnostic-ai/agents/reviewer.md")
			writeFile(t, path, "---\nname: reviewer\n"+c.fields+"---\nReview code.\n")
			execCLI(t, "sync")
			native := filepath.Join(dir, ".claude/agents/reviewer.md")
			before := readFile(t, native)
			if c.edit != "" {
				writeFile(t, native, "---\nname: reviewer\n"+c.edit+"---\nReview code.\n")
			}
			execCLI(t, "import", "claude")
			if got := readFile(t, path); !strings.Contains(got, c.want) {
				t.Errorf("canonical translation intent lost:\n%s", got)
			}
			execCLI(t, "sync")
			got := readFile(t, native)
			if c.edit == "" && got != before {
				t.Errorf("native output changed after import:\nbefore:\n%s\nafter:\n%s", before, got)
			}
			if c.absent != "" && strings.Contains(got, c.absent) {
				t.Errorf("native output restored %q:\n%s", c.absent, got)
			}
			if c.name == "edited fields" && (!strings.Contains(got, "haiku") || !strings.Contains(got, "Bash") || !strings.Contains(got, "disallowedTools: Edit")) {
				t.Errorf("native edits lost:\n%s", got)
			}
			if c.name == "edited null optout" && !strings.Contains(got, "disallowedTools: Bash") {
				t.Errorf("native restriction edit lost:\n%s", got)
			}
		})
	}
}

func TestImportFromClaude_RemovingAgentFrontmatterKeepsOnlyTranslationIntent(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/agents/reviewer.md", "---\nname: reviewer\nreadonly: true\nmodel: sonnet\ntools: [Read]\n---\nReview code.\n")
	execCLI(t, "sync")
	writeFile(t, ".claude/agents/reviewer.md", "Review code.\n")
	execCLI(t, "import", "claude")
	canonical := readFile(t, ".agnostic-ai/agents/reviewer.md")
	if !strings.Contains(canonical, "readonly: true") || !strings.Contains(canonical, "disallowedTools: null") {
		t.Errorf("canonical translation intent lost:\n%s", canonical)
	}
	execCLI(t, "sync")
	got := readFile(t, ".claude/agents/reviewer.md")
	for _, key := range []string{"model:", "tools:", "disallowedTools:", "readonly:"} {
		if strings.Contains(got, key) {
			t.Errorf("removed native %q resurrected:\n%s", key, got)
		}
	}
	if !strings.HasPrefix(got, "---\nname: reviewer\ndescription: reviewer\n---\n") {
		t.Errorf("Claude Code skips an agent without name and description:\n%s", got)
	}
}

func TestImportFromClaude_NativeRestrictionsDoNotInferReadonly(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".claude/agents/reviewer.md", "---\nname: reviewer\ndisallowedTools: Write, Edit, NotebookEdit\n---\nReview code.\n")
	execCLI(t, "import", "claude")
	if got := readFile(t, ".agnostic-ai/agents/reviewer.md"); strings.Contains(got, "readonly:") {
		t.Errorf("native tools guessed portable readonly:\n%s", got)
	}
}

func TestImportFromClaude_AliasedReadonlyOptoutSurvivesSyncImportSync(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/agents/reviewer.md", "---\nname: reviewer\nreadonly: true\nx-cursor: &opts {readonly: false, tools: [Read]}\nx-claude: *opts\n---\nReview code.\n")
	execCLI(t, "sync")
	before := readFile(t, ".claude/agents/reviewer.md")
	if strings.Contains(before, "disallowedTools:") {
		t.Fatalf("initial alias optout was not applied:\n%s", before)
	}
	before = strings.Replace(before, "Review code.", "Review code closely.", 1)
	writeFile(t, ".claude/agents/reviewer.md", before)
	execCLI(t, "import", "claude")
	canonical := readFile(t, ".agnostic-ai/agents/reviewer.md")
	if !strings.Contains(canonical, "x-claude: {readonly: false}") || strings.Contains(canonical, "*opts") {
		t.Errorf("aliased override was not preserved independently:\n%s", canonical)
	}
	execCLI(t, "sync")
	if got := readFile(t, ".claude/agents/reviewer.md"); got != before {
		t.Errorf("native alias output changed after import:\nbefore:\n%s\nafter:\n%s", before, got)
	}
}

// generatedEntry marks body as a document sync wrote, the only kind of
// entry point import still slices into rules: a hand-written one imports
// whole as the shared body.
func generatedEntry(body string) string {
	return header.Line(header.FormatMarkdown) + "\n" + body
}

func findOneHookFile(t *testing.T, dir, prefix string) string {
	t.Helper()
	return testutil.FindOneHookFile(t, dir, prefix)
}

// rootSources returns a Sources value pointing at root-level kind dirs,
// matching the importer test fixtures.
func rootSources() config.Sources { return importtest.RootSources() }
