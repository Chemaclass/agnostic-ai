package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImportTrae_RoundTripFixedPoint emits a bundle to trae, wipes the
// source specs, imports the emitted tree back, then re-emits. The
// second emit must byte-match the first: import reconstructs rules and
// agents (from `.trae/rules/`, reclassified by filename prefix), skills
// (from `.trae/skills/`, Trae's native SKILL.md folder tree), commands
// (from `.trae/commands/`), and MCP servers (from `.trae/mcp.json`'s
// `mcpServers` map, one stdio and one url-only entry so the url-implies-
// http inference round-trips too).
func TestImportTrae_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\n---\n\nagent body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "deploy.md"),
		"---\nname: deploy\ndescription: Ship it\n---\n\nRun the deploy steps.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "fs.yaml"),
		"name: fs\ncommand: npx\nargs: [\"-y\", \"@modelcontextprotocol/server-filesystem\"]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "linear.yaml"),
		"name: linear\ntype: http\nurl: https://mcp.linear.app\nheaders:\n  Authorization: Bearer ${LINEAR_TOKEN}\n")

	execCLI(t, "sync", "-t", "trae")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".trae/skills/my-skill/SKILL.md"]; !ok {
		t.Fatalf("first emit produced no skill folder: %v", keys(first))
	}
	if _, ok := first[".trae/commands/deploy.md"]; !ok {
		t.Fatalf("first emit produced no command file: %v", keys(first))
	}
	if _, ok := first[".trae/rules/r1.md"]; !ok {
		t.Fatalf("first emit produced no rule file: %v", keys(first))
	}
	if _, ok := first[".trae/mcp.json"]; !ok {
		t.Fatalf("first emit produced no mcp file: %v", keys(first))
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "trae")

	rule := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"))
	if !strings.Contains(rule, "rule one body") {
		t.Errorf("rule not reconstructed:\n%s", rule)
	}
	agent := readFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"))
	if !strings.Contains(agent, "agent body") {
		t.Errorf("agent not reconstructed:\n%s", agent)
	}
	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "description: An example skill") || !strings.Contains(skill, "Skill body here.") {
		t.Errorf("skill not reconstructed:\n%s", skill)
	}
	command := readFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "deploy.md"))
	if !strings.Contains(command, "description: Ship it") || !strings.Contains(command, "Run the deploy steps.") {
		t.Errorf("command not reconstructed:\n%s", command)
	}
	fs := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "fs.yaml"))
	if !strings.Contains(fs, "command: npx") {
		t.Errorf("stdio mcp not reconstructed:\n%s", fs)
	}
	linear := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "linear.yaml"))
	if !strings.Contains(linear, "url: https://mcp.linear.app") || !strings.Contains(linear, "type: http") {
		t.Errorf("http mcp not reconstructed with inferred type:\n%s", linear)
	}

	execCLI(t, "sync", "-t", "trae")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
}

// TestImportTrae_PreservesActivationFrontmatter proves the round trip
// keeps a non-default activation setting, not just that it does not
// corrupt a default one (TestImportTrae_RoundTripFixedPoint only
// exercises defaults). Without textedit.SplitMdcFrontmatter in
// importRulesDirectory, `globs` and `alwaysApply: false` had nowhere to
// go and a resync would have silently reverted to alwaysApply: true.
func TestImportTrae_PreservesActivationFrontmatter(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "scoped.md"),
		"---\nname: scoped\ndescription: TypeScript conventions\nglobs: src/**\nalwaysApply: false\n---\n\nscoped rule body\n")

	execCLI(t, "sync", "-t", "trae")
	emitted := readFile(t, filepath.Join(dir, ".trae", "rules", "scoped.md"))
	for _, want := range []string{"description: TypeScript conventions", "globs: src/**", "alwaysApply: false"} {
		if !strings.Contains(emitted, want) {
			t.Fatalf("first emit missing %q:\n%s", want, emitted)
		}
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "trae")

	imported := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "scoped.md"))
	for _, want := range []string{"description: TypeScript conventions", "globs: src/**", "alwaysApply: false", "scoped rule body"} {
		if !strings.Contains(imported, want) {
			t.Errorf("imported spec lost %q:\n%s", want, imported)
		}
	}

	execCLI(t, "sync", "-t", "trae")
	reemitted := readFile(t, filepath.Join(dir, ".trae", "rules", "scoped.md"))
	if reemitted != emitted {
		t.Errorf("re-emit diverged from the original:\n--- first ---\n%s\n--- second ---\n%s", emitted, reemitted)
	}
}

// TestImportTrae_LegacyFlatSkillStillImports covers a project synced
// before skills moved to a native folder: a flat
// `.trae/rules/skill-<name>.md` still round-trips as a skill.
func TestImportTrae_LegacyFlatSkillStillImports(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".trae", "rules", "skill-legacy.md"),
		"# Skill: legacy\n\nlegacy skill body\n")

	execCLI(t, "import", "trae")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "legacy.md"))
	if !strings.Contains(got, "legacy skill body") {
		t.Errorf("legacy flat skill not imported:\n%s", got)
	}
}

// trae must stay a known import source.
func TestImportTrae_KnownSourceWiredIn(t *testing.T) {
	if !importer.IsKnownImportSource("trae") {
		t.Error("trae should be a known import source")
	}
	sources := importSources()
	if !strings.Contains(sources, "trae") {
		t.Errorf("importSources() missing %q: %s", "trae", sources)
	}
}

func TestImportTrae_NoToolsRestrictionSurvivesSync(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".trae/agents/plain.md"), "---\nname: plain\ndescription: Text only\ntools: \"\"\n---\n\nRespond from supplied text.\n")
	execCLI(t, "import", "trae")
	imported := readFile(t, filepath.Join(dir, ".agnostic-ai/agents/plain.md"))
	if !strings.Contains(imported, "tools: \"\"") {
		t.Errorf("import lost empty tools:\n%s", imported)
	}
	execCLI(t, "sync", "-t", "trae")
	first := readFile(t, filepath.Join(dir, ".trae/agents/plain.md"))
	if !strings.Contains(first, "tools: \"\"\n") {
		t.Errorf("sync widened tools:\n%s", first)
	}
	execCLI(t, "import", "trae")
	execCLI(t, "sync", "-t", "trae")
	if second := readFile(t, filepath.Join(dir, ".trae/agents/plain.md")); second != first {
		t.Errorf("round trip changed agent:\n%s", second)
	}
	execCLI(t, "sync", "--check", "-t", "trae")
}

func TestImportTrae_RefusesNestedCommandWithMalformedFrontmatter(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".trae", "commands", "sub", "x.md"), "---\ndescription: \"unclosed\n---\nbody\n")
	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "trae"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), "parse ") || !strings.Contains(err.Error(), "x.md") {
		t.Errorf("import error = %v, want a parse error naming x.md", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".agnostic-ai", "commands", "sub", "x.md")); !os.IsNotExist(statErr) {
		t.Errorf("a command with unreadable frontmatter must not be written: %v", statErr)
	}
}

func TestImportTrae_NestedCommandsWithTheSameNameKeepTheFirstPath(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".trae", "commands", "b", "x.md"), "---\ndescription: Second.\n---\nSecond.\n")
	writeFile(t, filepath.Join(dir, ".trae", "commands", "a", "x.md"), "---\ndescription: First.\n---\nFirst.\n")
	got := runCaptured(t, "import", "trae")
	if want := `skipped .trae/commands/b/x.md: command "x" was kept from .trae/commands/a/x.md`; !strings.Contains(got, want) {
		t.Errorf("missing note %q:\n%s", want, got)
	}
	if got := readFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "a", "x.md")); !strings.Contains(got, "First.") {
		t.Errorf("the first nested command must import:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "commands", "b", "x.md")); !os.IsNotExist(err) {
		t.Errorf("the second command with the same name must be skipped: %v", err)
	}
}

func TestImportTrae_RootCommandsWithTheSameNameKeepTheFirstFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".trae", "commands", "a.md"), "---\nname: same\n---\nFirst.\n")
	writeFile(t, filepath.Join(dir, ".trae", "commands", "b.md"), "---\nname: same\n---\nSecond.\n")
	got := runCaptured(t, "import", "trae")
	if want := `skipped .trae/commands/b.md: command "same" was kept from .trae/commands/a.md`; !strings.Contains(got, want) {
		t.Errorf("missing note %q:\n%s", want, got)
	}
	if !strings.Contains(got, "--- error\n<nil>") {
		t.Errorf("a name clash must not fail the import:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dir, ".agnostic-ai", "commands", "a.md")); !strings.Contains(got, "First.") {
		t.Errorf("the first command must import:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "commands", "b.md")); !os.IsNotExist(err) {
		t.Errorf("the second command with the same name must not be written: %v", err)
	}
}
