package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/openhands"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportOpenhands_RejectsOutsideAgentOutput(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	project := fmt.Sprintf("version: 1\ntargets: [openhands]\noutputs:\n  openhands:\n    agents-dir: %q\n", t.TempDir())
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), project)
	const agent = "---\nname: original\n---\n\nProject agent.\n"
	writeFile(t, filepath.Join(dir, ".agents", "agents", "original.md"), agent)
	lock, err := acquireLedgerLock(dir, "import")
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	before := snapshotProject(t, dir)
	for _, args := range [][]string{{"import", "openhands", "--dry-run"}, {"import", "openhands"}} {
		if _, err := runCLI(t, args...); err == nil || !strings.Contains(err.Error(), "OpenHands agent folder outside the project") {
			t.Errorf("%v: expected refusal of external output, got %v", args, err)
		}
		assertProjectUnchanged(t, before, snapshotProject(t, dir))
	}
}

func TestImportOpenhands_ReadsAbsoluteInProjectAgentOutput(t *testing.T) {
	assertDryRunMatchesRealImport(t, "openhands", func(t *testing.T, dir string) {
		t.Helper()
		agents := filepath.Join(dir, "custom-agents")
		project := fmt.Sprintf("version: 1\ntargets: [openhands]\noutputs:\n  openhands:\n    agents-dir: %q\n", agents)
		writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), project)
		writeFile(t, filepath.Join(agents, "reviewer.md"), "---\nname: reviewer\n---\n\nReview the diff.\n")
	})
}

// seedOpenhandsBundle writes one spec per kind the openhands adapter
// emits: an always-on rule, a path-triggered rule, an agent, a skill, a
// multi-command hook group, and an environment whose `install` becomes
// `.openhands/setup.sh`.
func seedOpenhandsBundle(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md"),
		"---\nname: style\n---\n\nKeep functions short.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "api.md"),
		"---\nname: api\npaths:\n  - src/api/**/*.ts\n  - '**/*.route.ts'\n---\n\nValidate every request with zod.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\ndescription: Reviews diffs\nmodel: sonnet\n---\n\nReview the diff.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "release", "SKILL.md"),
		"---\nname: release\ndescription: Cut a release\n---\n\nTag and publish.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "gate.yaml"),
		"name: gate\nevent: Stop\nmatcher: \"*\"\ncommand:\n  - make lint\n  - make test\ntimeout: 120\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"),
		"name: guard\nevent: PreToolUse\nmatcher: terminal\ncommand: .openhands/hooks/guard.sh\nasync: true\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "environments", "dev.yaml"),
		"name: dev\ninstall: |\n  go mod download\n  make tools\n")
}

// TestImportOpenhands_RoundTripFixedPoint emits every kind the
// openhands adapter writes, wipes the specs, imports the tree back, and
// re-emits. The second emit must byte-match the first.
func TestImportOpenhands_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	seedOpenhandsBundle(t, dir)

	execCLI(t, "sync", "-t", "openhands")
	first := snapshotEmitted(t, dir)
	for _, want := range []string{
		".agents/skills/api.md", ".agents/skills/release/SKILL.md",
		".agents/agents/reviewer.md", ".openhands/hooks.json", ".openhands/setup.sh",
	} {
		if _, ok := first[want]; !ok {
			t.Fatalf("first sync wrote no %s: %v", want, keys(first))
		}
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "openhands")

	api := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "api.md"))
	if !strings.Contains(api, "src/api/**/*.ts") || !strings.Contains(api, "Validate every request with zod.") {
		t.Errorf("path-triggered rule not reconstructed as a rule:\n%s", api)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "skills", "api")); !os.IsNotExist(err) {
		t.Errorf("path-triggered rule also imported as a skill: %v", err)
	}
	env := readFile(t, filepath.Join(dir, ".agnostic-ai", "environments", "openhands-setup.yaml"))
	if !strings.Contains(env, "go mod download") || strings.Contains(env, "#!/bin/bash") {
		t.Errorf("setup script not reconstructed as an install body:\n%s", env)
	}
	execCLI(t, "sync", "-t", "openhands")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
	if len(second) != len(first) {
		t.Errorf("re-emit wrote %d files, first emit wrote %d: %v", len(second), len(first), keys(second))
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
}

func TestImportOpenhands_ReadsScopedRuleFromSkillFolder(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\n")
	const old = ".agents/skills/api/SKILL.md"
	const rule = "---\npaths: [src/api/**]\n---\n\nValidate requests.\n"
	writeFile(t, old, rule)

	execCLI(t, "import", "openhands")
	if got := readFile(t, ".agnostic-ai/rules/api.md"); !strings.Contains(got, "src/api/**") || !strings.Contains(got, "Validate requests.") {
		t.Errorf("import lost rule paths or body:\n%s", got)
	}
	if _, err := os.Stat(".agnostic-ai/skills/api"); !os.IsNotExist(err) {
		t.Errorf("expected no skill spec for the rule, got %v", err)
	}
	execCLI(t, "sync", "-t", "openhands")
	if got := readFile(t, ".agents/skills/api.md"); !strings.Contains(got, "src/api/**") || !strings.Contains(got, "Validate requests.") {
		t.Errorf("sync lost rule paths or body:\n%s", got)
	}
	if got := readFile(t, old); got != rule {
		t.Errorf("sync changed the hand-written rule:\n%s", got)
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
}

func TestImportOpenhands_RoundTripsReservedRuleAndSameNameSkill(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands, codex]\n")
	writeFile(t, ".agnostic-ai/rules/skill.md", "---\nname: skill\npaths: [docs/**]\n---\n\nCheck docs links.\n")
	writeFile(t, ".agnostic-ai/rules/skill-path-rule.md", "---\nname: skill-path-rule\npaths: [tests/**]\n---\n\nReview tests.\n")
	writeFile(t, ".agnostic-ai/rules/release.md", "---\nname: release\npaths: [release/**]\n---\n\nReview release files.\n")
	writeFile(t, ".agnostic-ai/skills/release/SKILL.md", "---\nname: release\ndescription: Cut a release\n---\n\nTag and publish.\n")

	execCLI(t, "sync")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".agents/skills/skill-path-rule-2.md"]; !ok {
		t.Fatal("sync did not write the reserved rule under a distinct filename")
	}
	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "openhands")
	for path, want := range map[string]string{
		".agnostic-ai/rules/skill.md":           "Check docs links.",
		".agnostic-ai/rules/skill-path-rule.md": "Review tests.",
		".agnostic-ai/rules/release.md":         "Review release files.",
		".agnostic-ai/skills/release/SKILL.md":  "Tag and publish.",
	} {
		if got := readFile(t, path); !strings.Contains(got, want) {
			t.Errorf("%s is missing %q:\n%s", path, want, got)
		}
	}
	execCLI(t, "sync")
	assertEmittedEqual(t, first, snapshotEmitted(t, dir))
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
}

// Sync no longer writes config.toml, but a team on legacy OpenHands (V0)
// still has one, so import keeps reading its `[mcp]` table into specs
// (#1259). A remote element has no name and takes its URL host.
func TestImportOpenhands_ReadsLegacyConfigTOMLMCP(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	writeFile(t, filepath.Join(dir, "config.toml"), `[core]
workspace_base = "./workspace"

[mcp]
sse_servers = ["https://docs.example.test/sse"]
shttp_servers = [{ url = "https://search.example.test/mcp", api_key = "secret", timeout = 1800 }, { url = "https://mcp.notion.com/mcp", auth = "oauth" }]

[[mcp.stdio_servers]]
name = "fs"
command = "npx"
args = ["-y", "@modelcontextprotocol/server-filesystem"]
env = { ROOT = "/tmp" }
`)

	execCLI(t, "import", "openhands")

	mcps := filepath.Join(dir, ".agnostic-ai", "mcps")
	for file, wants := range map[string][]string{
		"fs.yaml":                  {"command: npx", "@modelcontextprotocol/server-filesystem", "ROOT: ${ROOT}"},
		"docs-example-test.yaml":   {"type: sse", "url: https://docs.example.test/sse"},
		"search-example-test.yaml": {"type: http", "api_key: secret", "timeout: 1800"},
		"mcp-notion-com.yaml":      {"type: http", "auth: oauth"},
	} {
		got := readFile(t, filepath.Join(mcps, file))
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s lacks %q:\n%s", file, want, got)
			}
		}
	}
}

// OpenHands documents snake_case event keys with no wrapper as its own
// layout, and the Claude shape as equally supported. A hand-written
// file in the native shape must import with PascalCase events.
func TestImportOpenhands_ReadsNativeSnakeCaseHooks(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	writeFile(t, filepath.Join(dir, ".openhands", "hooks.json"), `{
  "stop": [{"matcher": "*", "hooks": [{"command": ".openhands/hooks/quality_gate.sh", "timeout": 120}]}],
  "pre_tool_use": [{"matcher": "terminal", "hooks": [{"type": "command", "command": "./guard.sh"}]}]
}`)

	execCLI(t, "import", "openhands")

	hooks := readDirNames(t, filepath.Join(dir, ".agnostic-ai", "hooks"))
	if len(hooks) != 2 {
		t.Fatalf("want 2 hook specs, got %v", hooks)
	}
	all := ""
	var allSb140 strings.Builder
	for _, h := range hooks {
		allSb140.WriteString(readFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", h)))
	}
	all += allSb140.String()
	for _, want := range []string{"event: Stop", "on: before-tool", "match: shell", "command: .openhands/hooks/quality_gate.sh", "timeout: 120"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in imported hooks:\n%s", want, all)
		}
	}
}

// OpenHands still reads the legacy `.openhands/microagents/` and
// `.openhands/skills/` trees. A flat file loads in full unless it
// carries `triggers` (keyword skill) or `paths` (path-triggered rule).
func TestImportOpenhands_ReadsLegacyMicroagents(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	writeFile(t, filepath.Join(dir, ".openhands", "microagents", "repo.md"),
		"---\nagent: CodeActAgent\n---\n\nRun make test before committing.\n")
	writeFile(t, filepath.Join(dir, ".openhands", "microagents", "docker.md"),
		"---\ntriggers:\n  - docker\n  - container\n---\n\nUse docker compose v2.\n")
	writeFile(t, filepath.Join(dir, ".openhands", "skills", "migrations.md"),
		"---\npaths: db/migrations/**\n---\n\nKeep migrations reversible.\n")
	writeFile(t, filepath.Join(dir, ".openhands", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Deploy the app\n---\n\nRun the deploy script.\n")

	execCLI(t, "import", "openhands")

	repo := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "repo.md"))
	if !strings.Contains(repo, "Run make test before committing.") || strings.Contains(repo, "paths") {
		t.Errorf("always-on microagent not imported as an unscoped rule:\n%s", repo)
	}
	migrations := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "migrations.md"))
	if !strings.Contains(migrations, "db/migrations/**") {
		t.Errorf("path-triggered legacy file lost its paths:\n%s", migrations)
	}
	docker := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "docker", "SKILL.md"))
	for _, want := range []string{"name: docker", "x-openhands:", "- docker", "Use docker compose v2."} {
		if !strings.Contains(docker, want) {
			t.Errorf("keyword microagent missing %q:\n%s", want, docker)
		}
	}
	deploy := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy", "SKILL.md"))
	if !strings.Contains(deploy, "Run the deploy script.") {
		t.Errorf("legacy skill folder not imported:\n%s", deploy)
	}
}

// `.agents/skills/` wins over the legacy trees on a name clash, the
// precedence OpenHands itself applies.
func TestImportOpenhands_AgentsSkillsWinOverLegacy(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	writeFile(t, filepath.Join(dir, ".agents", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Deploy\n---\n\nCurrent steps.\n")
	writeFile(t, filepath.Join(dir, ".openhands", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Deploy\n---\n\nLegacy steps.\n")

	execCLI(t, "import", "openhands")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy", "SKILL.md"))
	if !strings.Contains(got, "Current steps.") {
		t.Errorf("legacy skill overrode .agents/skills:\n%s", got)
	}
}

func TestImportOpenhands_DryRunMatchesRealImport(t *testing.T) {
	assertDryRunMatchesRealImport(t, "openhands", func(t *testing.T, dir string) {
		t.Helper()
		seedOpenhandsBundle(t, dir)
		execCLI(t, "sync", "-t", "openhands")
		if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
			t.Fatal(err)
		}
	})
}

func readDirNames(t *testing.T, dir string) []string {
	t.Helper()
	return testutil.ReadDirNames(t, dir)
}

func TestImportOpenhands_PreservesAgentSkills(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	path := filepath.Join(dir, ".agents/agents/reviewer.md")
	writeFile(t, path, "---\nname: reviewer\ndescription: Review code\nskills: [security-review]\n---\n\nReview changes.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got := readFile(t, path)
	if !strings.Contains(got, "security-review") {
		t.Errorf("missing skill in %s", got)
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
	writeFile(t, path, "---\nname: reviewer\ndescription: Review code\n---\n\nReview changes.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	if got := readFile(t, path); strings.Contains(got, "security-review") {
		t.Errorf("deleted native field returned: %s", got)
	}
}

func TestImportOpenhands_PreservesAgentToolsPermissionModeAndColor(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	path := filepath.Join(dir, ".agents/agents/editor.md")
	writeFile(t, path, "---\nname: editor\ndescription: Edit files\ntools: [file_editor]\npermission_mode: always_confirm\ncolor: blue\n---\n\nEdit files.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got := readFile(t, path)
	for _, want := range []string{"file_editor", "permission_mode: always_confirm", "color: blue"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
	writeFile(t, path, "---\nname: editor\ndescription: Edit files\n---\n\nEdit files.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got = readFile(t, path)
	for _, gone := range []string{"file_editor", "permission_mode", "color"} {
		if strings.Contains(got, gone) {
			t.Errorf("deleted native field %q returned: %s", gone, got)
		}
	}
}

func TestImportOpenhands_PreservesScopedNullModel(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/agents/reviewer.md"), "---\nname: reviewer\ndescription: Review code\nmodel: shared-model\nx-openhands:\n  model: null\n  skills: [review]\n---\n\nReview changes.\n")
	path := filepath.Join(dir, ".agents/agents/reviewer.md")
	writeFile(t, path, "---\nname: reviewer\ndescription: Review code\nskills: [review]\n---\n\nReview changes.\n")
	execCLI(t, "import", "openhands", "--overwrite")
	execCLI(t, "sync", "-t", "openhands")
	if got := readFile(t, path); strings.Contains(got, "shared-model") {
		t.Errorf("scoped null model was lost: %s", got)
	}
}

func TestImportOpenhands_KeepsFolderSkillTriggers(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	skill := filepath.Join(dir, ".agents", "skills", "inspect")
	writeFile(t, filepath.Join(skill, "SKILL.md"),
		"---\nname: inspect\ndescription: Inspect the build\ntriggers:\n  - inspect\n---\n\nLook at the build.\n")
	writeFile(t, filepath.Join(skill, "scripts", "check.sh"), "echo ok\n")

	execCLI(t, "import", "openhands")

	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "inspect", "SKILL.md"))
	if !strings.Contains(spec, "x-openhands:") || !strings.Contains(spec, "- inspect") {
		t.Errorf("triggers not kept under x-openhands:\n%s", spec)
	}
	if strings.Contains(strings.SplitN(spec, "x-openhands:", 2)[0], "triggers:") {
		t.Errorf("triggers left at the top level:\n%s", spec)
	}
	if got := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "inspect", "scripts", "check.sh")); got != "echo ok\n" {
		t.Errorf("bundled asset changed: %q", got)
	}

	execCLI(t, "sync", "-t", "openhands")
	native := readFile(t, filepath.Join(skill, "SKILL.md"))
	if !strings.Contains(native, "triggers:") || !strings.Contains(native, "- inspect") {
		t.Errorf("sync dropped triggers:\n%s", native)
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
	writeFile(t, filepath.Join(skill, "SKILL.md"),
		"---\nname: inspect\ndescription: Inspect the build\n---\n\nLook at the build.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	if got := readFile(t, filepath.Join(skill, "SKILL.md")); strings.Contains(got, "triggers") {
		t.Errorf("deleted triggers returned:\n%s", got)
	}
}

func TestImportOpenhands_PreservesAgentHooksAndMaxIterations(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	path := filepath.Join(dir, ".agents/agents/runner.md")
	writeFile(t, path, "---\nname: runner\ndescription: Run tasks\nmax_iteration_per_run: 7\nmax_budget_per_run: 1.5\nprofile_store_dir: profiles\ncondenser:\n  type: llm\nmcp_config:\n  mcpServers: {}\nhooks:\n  stop:\n    - matcher: \"*\"\n      hooks:\n        - command: ./check.sh\n---\n\nRun tasks.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got := readFile(t, path)
	for _, want := range []string{"max_iteration_per_run: 7", "hooks:", "./check.sh", "max_budget_per_run: 1.5", "profile_store_dir: profiles", "condenser:", "mcp_config:"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
	writeFile(t, path, "---\nname: runner\ndescription: Run tasks\nmax_iteration_per_run: 7\nmax_budget_per_run: 1.5\n---\n\nRun tasks.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got = readFile(t, path)
	for _, gone := range []string{"hooks", "check.sh", "profile_store_dir", "condenser", "mcp_config"} {
		if strings.Contains(got, gone) {
			t.Errorf("deleted native field %q returned: %s", gone, got)
		}
	}
	for _, want := range []string{"max_iteration_per_run: 7", "max_budget_per_run: 1.5"} {
		if !strings.Contains(got, want) {
			t.Errorf("kept field %q lost in %s", want, got)
		}
	}
	writeFile(t, path, "---\nname: runner\ndescription: Run tasks\n---\n\nRun tasks.\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got = readFile(t, path)
	for _, gone := range []string{"max_iteration_per_run", "hooks", "check.sh", "max_budget_per_run", "profile_store_dir", "condenser", "mcp_config"} {
		if strings.Contains(got, gone) {
			t.Errorf("deleted native field %q returned: %s", gone, got)
		}
	}
}

func TestImportOpenhands_KeepsAgentMCPServers(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	path := filepath.Join(dir, ".agents/agents/web-researcher.md")
	writeFile(t, path, "---\nname: web-researcher\ndescription: Researches\ntools:\n  - file_editor\nmcp_servers:\n  fetch:\n    command: uvx\n    args:\n      - mcp-server-fetch\n  search:\n    command: uvx\n    args:\n      - mcp-server-search\n---\n\nBody\n")
	execCLI(t, "import", "openhands")
	specBytes := readFile(t, filepath.Join(dir, ".agnostic-ai/agents/web-researcher.md"))
	if before, _, _ := strings.Cut(specBytes, "x-openhands:"); strings.Contains(before, "mcp_servers") {
		t.Errorf("mcp_servers left at the top level:\n%s", specBytes)
	}
	execCLI(t, "sync", "-t", "openhands")
	got := readFile(t, path)
	for _, want := range []string{"mcp_servers:", "fetch:", "mcp-server-fetch", "search:", "mcp-server-search"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")

	writeFile(t, path, "---\nname: web-researcher\ndescription: Researches\ntools:\n  - file_editor\nmcp_servers:\n  fetch:\n    command: uvx\n    args:\n      - mcp-server-fetch\n---\n\nBody\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got = readFile(t, path)
	if !strings.Contains(got, "mcp-server-fetch") || strings.Contains(got, "mcp-server-search") {
		t.Errorf("one removed server not dropped alone: %s", got)
	}

	writeFile(t, path, "---\nname: web-researcher\ndescription: Researches\ntools:\n  - file_editor\n---\n\nBody\n")
	execCLI(t, "import", "openhands")
	execCLI(t, "sync", "-t", "openhands")
	got = readFile(t, path)
	if strings.Contains(got, "mcp_servers") || strings.Contains(got, "fetch") {
		t.Errorf("removed mcp_servers returned: %s", got)
	}
	if !strings.Contains(got, "file_editor") {
		t.Errorf("kept tools lost: %s", got)
	}
}

func TestImportOpenhands_KeepsHookTimeoutsAndAsyncInOrder(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [openhands]\n")
	const native = `{"hooks":{"PreToolUse":[{"matcher":"terminal","hooks":[
 {"type":"command","command":"echo repeated","timeout":5,"async":true},
 {"type":"command","command":"echo repeated","timeout":60},
 {"type":"command","command":"echo default"},
 {"type":"command","command":"echo middle","timeout":5,"async":true},
 {"type":"command","command":"echo last","timeout":5}]}]}}`
	path := filepath.Join(dir, ".openhands", "hooks.json")
	writeFile(t, path, native)
	execCLI(t, "import", "openhands")
	if names := readDirNames(t, filepath.Join(dir, ".agnostic-ai", "hooks")); len(names) != 5 {
		t.Errorf("want 5 timeout/async runs, got %v", names)
	}
	execCLI(t, "sync")
	first := readFile(t, path)
	var want, got struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				groupedHookFixtureEntry
				Async bool `json:"async"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(native), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(first), &got); err != nil {
		t.Fatal(err)
	}
	for _, group := range got.Hooks["PreToolUse"] {
		for i := range group.Hooks {
			group.Hooks[i].Command = adapters.StripHookTargetExport(group.Hooks[i].Command, "openhands")
		}
	}
	if !reflect.DeepEqual(got.Hooks["PreToolUse"], want.Hooks["PreToolUse"]) {
		t.Errorf("per-command timeout, async, or order changed:\n%s", first)
	}
	execCLI(t, "import", "openhands")
	execCLI(t, "sync")
	if next := readFile(t, path); next != first {
		t.Errorf("second round trip changed hooks:\n%s\nwant\n%s", next, first)
	}
	execCLI(t, "sync", "--check")
}

func TestImportOpenhands_PreservesProjectAgentDirectoryPrecedence(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\noutputs:\n  openhands:\n    agents-dir: custom/agents\n")
	for path, fixture := range map[string]string{
		".agents/agents/primary.md":      "---\nname: review\ndescription: Primary\n---\nReview.\n",
		".openhands/agents/other.md":     "---\nname: review\ndescription: Shadowed\n---\nReview.\n",
		".openhands/agents/secondary.md": "---\ndescription: Secondary\nskills: [review]\n---\nReview.\n",
		".openhands/agents/README.md":    "# Native agent notes\n",
		"custom/agents/custom.md":        "---\ndescription: Configured path\n---\nReview.\n",
		".agnostic-ai/agents/primary.md": "---\nname: review\ndescription: Primary\n---\nReview.\n",
	} {
		writeFile(t, path, fixture)
	}
	out, err := importOutput(t, "import", "openhands", "--dry-run", "--diff")
	if err != nil || !strings.Contains(out, ".agnostic-ai/agents/secondary.md") || !strings.Contains(out, ".agnostic-ai/agents/custom.md") {
		t.Fatalf("preview missed an agent directory: %v\n%s", err, out)
	}
	execCLI(t, "import", "openhands")
	if got := readDirNames(t, ".agnostic-ai/agents"); strings.Join(got, ",") != "custom.md,primary.md,secondary.md" {
		t.Errorf("imported agents = %v", got)
	}
	if got := readFile(t, ".agnostic-ai/agents/primary.md"); !strings.Contains(got, "description: Primary") {
		t.Errorf("secondary agent shadowed primary or lost prior portable path: %s", got)
	}
	execCLI(t, "sync", "-t", "openhands")
	got := readFile(t, "custom/agents/secondary.md")
	_, meta, _, err := spec.SplitFrontmatter([]byte(got))
	if err != nil || !reflect.DeepEqual(meta["skills"], []any{"review"}) {
		t.Errorf("secondary agent's native skills did not round-trip: %v, %s", err, got)
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
	execCLI(t, "lint")
}

func TestImportOpenhands_SyncNamesShadowedAgentByItsNativePath(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	const source = ".openhands/agents/custom.md"
	const body = "---\nname: review\ndescription: Check code\n---\nReview changes.\n"
	writeFile(t, source, body)
	writeFile(t, ".openhands/agents/helper.md", "---\ndescription: Check docs\n---\nReview docs.\n")
	execCLI(t, "import", "openhands")
	out, err := runCLI(t, "sync", "--gitignore", "off")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	for _, path := range []string{source, ".openhands/agents/helper.md"} {
		if strings.Count(filepath.ToSlash(out), "takes precedence over "+path) != 1 {
			t.Errorf("expected one OpenHands warning for %s: %s", path, out)
		}
	}
	if got := readFile(t, filepath.Join(dir, source)); got != body {
		t.Errorf("sync changed the fallback agent: %s", got)
	}
	if got := readFile(t, filepath.Join(dir, ".agents/agents/review.md")); !strings.Contains(got, "Review changes.") {
		t.Errorf("missing primary agent body: %s", got)
	}
	execCLI(t, "sync", "--check", "--gitignore", "off")
}

func TestSyncOpenhands_SkipsWarningsForUnmanagedPrimaryAgents(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\nsync:\n  unmanaged: [.agents/agents/review.md]\n")
	const body = "---\nname: review\ndescription: Check code\n---\nReview changes.\n"
	writeFile(t, ".agnostic-ai/agents/review.md", body)
	writeFile(t, ".openhands/agents/custom.md", body)
	out, err := runCLI(t, "sync", "--gitignore", "off")
	if err != nil || strings.Contains(out, "takes precedence over") {
		t.Errorf("sync should skip unmanaged primary agents: %v\n%s", err, out)
	}
}

func TestSyncOpenhands_SkipsAnAgentSeenThroughALinkedDirectory(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	writeFile(t, ".agnostic-ai/agents/review.md", "---\nname: review\ndescription: Check code\n---\nReview changes.\n")
	execCLI(t, "sync", "--gitignore", "off")
	testutil.SymlinkOrSkip(t, filepath.Join(dir, ".agents/agents"), filepath.Join(dir, ".openhands/agents"))
	out, err := runCLI(t, "sync", "--gitignore", "off")
	if err != nil || strings.Contains(out, "takes precedence over") {
		t.Errorf("sync should recognize the same agent through either directory: %v\n%s", err, out)
	}
}

func TestSyncOpenhands_ReportsAHardLinkedFallbackAgent(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	writeFile(t, ".agnostic-ai/agents/review.md", "---\nname: review\ndescription: Check code\n---\nReview changes.\n")
	execCLI(t, "sync", "--gitignore", "off")
	if err := os.MkdirAll(".openhands/agents", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(".agents/agents/review.md", ".openhands/agents/review.md"); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	out, err := runCLI(t, "sync", "--gitignore", "off")
	if err != nil || !strings.Contains(filepath.ToSlash(out), "takes precedence over .openhands/agents/review.md") {
		t.Errorf("sync should report the separate fallback path: %v\n%s", err, out)
	}
}

func TestSyncOpenhands_RejectsMisalignedCommandNames(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	writeFile(t, ".agnostic-ai/hooks/check.yaml", "name: check\nevent: Stop\ntarget: openhands\ncommand: [lint, test]\nx-openhands:\n  names: [lint]\n")
	out, err := runCLI(t, "sync", "--gitignore", "off")
	if err == nil || !strings.Contains(err.Error()+out, "x-openhands.names") {
		t.Errorf("expected a names error, got %v and %s", err, out)
	}
}

func TestImportOpenhands_RefusesLiteralCredentialInCommandName(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	writeFile(t, ".openhands/hooks.json", `{"pre_tool_use":[{"matcher":"terminal","hooks":[{"type":"command","name":"https://hooks.slack.com/services/example/fixture/value","command":"echo hello"}]}]}`)
	out, err := runCLI(t, "import", "openhands")
	if err == nil || !strings.Contains(err.Error(), "literal credential") || strings.Contains(out+err.Error(), "hooks.slack.com") {
		t.Errorf("expected a redacted credential error, got %v and %s", err, out)
	}
}

func TestImportOpenhands_ReimportsNamesForRepeatedCommandsWithDifferentSettings(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	const src = ".openhands/hooks.json"
	writeFile(t, src, `{"pre_tool_use":[{"matcher":"terminal","hooks":[{"type":"command","command":"lint"}]}]}`)
	execCLI(t, "import", "openhands")
	writeFile(t, src, `{"pre_tool_use":[{"matcher":"terminal","hooks":[
		{"type":"command","command":"lint"},
		{"type":"command","command":"lint","async":true,"name":"background"},
		{"type":"command","command":"lint","timeout":8}
	]}]}`)
	execCLI(t, "import", "openhands")
	if files := sharedHookFiles(t); len(files) != 3 {
		t.Errorf("appending runs should create two more specs, got %v", files)
	}
	writeFile(t, src, `{"pre_tool_use":[{"matcher":"terminal","hooks":[
		{"type":"command","command":"lint","name":"first"},
		{"type":"command","command":"lint","async":true,"name":"background"},
		{"type":"command","command":"lint","timeout":8,"name":"limited"}
	]}]}`)
	execCLI(t, "import", "openhands", "--overwrite")
	execCLI(t, "sync", "-t", "openhands")
	var native struct {
		Hooks map[string][]openhands.HookGroup
	}
	if err := json.Unmarshal([]byte(readFile(t, src)), &native); err != nil {
		t.Fatal(err)
	}
	groups := native.Hooks["PreToolUse"]
	if len(groups) != 1 || len(groups[0].Hooks) != 3 {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	got := groups[0].Hooks
	if got[0].Name != "first" || got[1].Name != "background" || !got[1].Async || got[2].Name != "limited" || got[2].Timeout == nil || *got[2].Timeout != 8 {
		t.Errorf("reimport mixed up repeated commands: %+v", got)
	}
}

func TestImportOpenhands_UpdatesAndClearsCommandNamesWithOverwrite(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	const src = ".openhands/hooks.json"
	writeFile(t, src, `{"stop":[{"hooks":[{"type":"command","command":"lint","name":"initial"}]}]}`)
	execCLI(t, "import", "openhands")
	files := sharedHookFiles(t)
	if len(files) != 1 {
		t.Fatalf("expected one hook, got %v", files)
	}
	for name, content := range files {
		writeFile(t, filepath.Join(".agnostic-ai/hooks", name), strings.Replace(content, "initial", "local", 1))
	}
	writeFile(t, src, `{"stop":[{"hooks":[{"type":"command","command":"lint","name":"updated"}]}]}`)
	if _, err := runCLI(t, "import", "openhands"); err == nil || !strings.Contains(err.Error(), "--overwrite") {
		t.Errorf("changing a locally edited name must require --overwrite, got %v", err)
	}
	execCLI(t, "import", "openhands", "--overwrite")
	execCLI(t, "sync", "-t", "openhands")
	if got := readFile(t, src); !strings.Contains(got, `"updated"`) {
		t.Errorf("reimport did not update the handler name: %s", got)
	}
	writeFile(t, src, `{"stop":[{"hooks":[{"type":"command","command":"lint"}]}]}`)
	execCLI(t, "import", "openhands", "--overwrite")
	execCLI(t, "sync", "-t", "openhands")
	if got := readFile(t, src); strings.Contains(got, `"name"`) || !strings.Contains(got, "lint") {
		t.Errorf("reimport did not clear the handler name: %s", got)
	}
}

func TestImportOpenhands_LeavesRelocatedHookInItsSubdirectory(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	const src = ".openhands/hooks.json"
	writeFile(t, src, `{"stop":[{"hooks":[{"type":"command","command":"lint"}]}]}`)
	execCLI(t, "import", "openhands")
	files := sharedHookFiles(t)
	if len(files) != 1 {
		t.Fatalf("expected one hook, got %v", files)
	}
	for name, content := range files {
		path := filepath.Join(".agnostic-ai/hooks", name)
		moved := filepath.Join(".agnostic-ai/hooks/team", name)
		if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path, moved); err != nil {
			t.Fatal(err)
		}
		writeFile(t, src, `{"stop":[{"hooks":[{"type":"command","command":"lint","name":"check"}]}]}`)
		execCLI(t, "import", "openhands", "--overwrite")
		if _, err := os.Stat(path); !os.IsNotExist(err) || readFile(t, moved) != content {
			t.Errorf("reimport should keep only the relocated hook, stat %s: %v", path, err)
		}
	}
}

func TestImportOpenhands_PreservesSDKModelHooksInMatcherOrder(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	writeFile(t, ".openhands/hooks.json", `{"pre_tool_use":[{"matcher":"terminal","hooks":[
		{"type":"command","command":"printf first","name":"lint"},
		{"type":"command","command":"printf second","name":"check"},
		{"type":"command","command":"printf third"},
		{"type":"prompt","name":"review prompt","prompt":"Review the fixture.","timeout":10},
		{"type":"agent","name":"review agent","system_prompt":"Review the fixture.","tools":["read"],"max_iterations":0},
		{"type":"command","command":"printf last"}
	]}]}`)
	// An earlier import grouped these three commands without their names.
	const previous = "openhands-000000000-000000000-pretooluse-terminal-a5498d70"
	writeFile(t, ".agnostic-ai/hooks/"+previous+".yaml", `command:
    - printf first
    - printf second
    - printf third
on: before-tool
match: shell
name: `+previous+"\ntarget: openhands\n")
	execCLI(t, "import", "openhands", "--overwrite")
	if got := readFile(t, ".agnostic-ai/hooks/"+previous+".yaml"); !strings.Contains(got, "x-openhands:") {
		t.Errorf("reimport left the previous command group unchanged: %s", got)
	}
	execCLI(t, "validate")
	execCLI(t, "lint")
	execCLI(t, "sync", "-t", "openhands")
	out := readFile(t, ".openhands/hooks.json")
	var native struct {
		Hooks map[string][]openhands.HookGroup
	}
	if err := json.Unmarshal([]byte(out), &native); err != nil {
		t.Fatalf("parse synced hooks: %v", err)
	}
	groups := native.Hooks["PreToolUse"]
	if len(groups) != 1 || groups[0].Matcher != "terminal" {
		t.Fatalf("native matcher changed: %s", out)
	}
	got := groups[0].Hooks
	for i := range got {
		if got[i].Type == "command" {
			got[i].Command = adapters.StripHookTargetExport(got[i].Command, "openhands")
		}
	}
	want := []openhands.HookEntry{
		{Type: "command", Name: "lint", Command: "printf first"},
		{Type: "command", Name: "check", Command: "printf second"},
		{Type: "command", Command: "printf third"},
		{Type: "prompt", Name: "review prompt", Prompt: "Review the fixture.", Timeout: new(10)},
		{Type: "agent", Name: "review agent", SystemPrompt: "Review the fixture.", Tools: []string{"read"}, MaxIterations: new(0)},
		{Type: "command", Command: "printf last"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("native handlers = %+v, want %+v", got, want)
	}
	execCLI(t, "sync", "--check", "-t", "openhands")
}

func TestValidate_OpenhandsSDKAgentHookNeedsNoCommandOrPrompt(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [openhands]\nbuiltins: []\n")
	path := ".agnostic-ai/hooks/check.yaml"
	writeFile(t, path, "name: check\nevent: Stop\ntargets: [openhands]\ntype: agent\n")
	execCLI(t, "validate")
	execCLI(t, "lint")
	execCLI(t, "sync", "-t", "openhands")
	if out := readFile(t, ".openhands/hooks.json"); !strings.Contains(out, `"type": "agent"`) {
		t.Errorf("agent hook was omitted: %s", out)
	}
	for _, tc := range []struct{ fields, want string }{
		{"type: prompt", "require prompt text"},
		{"type: agent\n  command: printf fixture", "require no command"},
		{"type: agent\n  async: true", "require async to be off"},
	} {
		writeFile(t, path, "name: check\nevent: Stop\ntarget: openhands\nx-openhands:\n  "+tc.fields+"\n")
		for _, cmd := range []string{"validate", "lint"} {
			out, err := runCLI(t, cmd)
			if err == nil || !strings.Contains(out, tc.want) {
				t.Errorf("%s: wanted %s, got %v\n%s", cmd, tc.want, err, out)
			}
		}
	}
}
