package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const packApplyFixtureSource = "./fixture/sample-pack"
const packApplyFixtureName = "sample-pack"
const packApplyFixtureMCP = "library-demo"
const packApplyOtherServer = "{\r\n  \"mcpServers\": { \"other\": { \"command\": \"fixture-other\" } }\r\n}"

func makePackApplyFixture(t *testing.T, withSkill bool) {
	t.Helper()
	testutil.TempCwd(t)
	writeFile(t, filepath.Join(packApplyFixtureSource, "mcps", "demo.yaml"), "name: library-demo\ncommand: fixture-program\nargs: [show]\n")
	if withSkill {
		skill := filepath.Join(packApplyFixtureSource, "skills", "guide")
		writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: guide\ndescription: Read the sample guide\n---\n\nRead the reference.\n")
		writeFile(t, filepath.Join(skill, "references", "sample.txt"), "reference text\n")
	}
}

func runPackApplyFixture(t *testing.T, source string, args ...string) string {
	t.Helper()
	out, err := runCLI(t, append([]string{"packs", "apply", source}, args...)...)
	if err != nil {
		t.Fatalf("packs apply: %v\n%s", err, out)
	}
	return out
}

func wantPackApplyLaunch(t *testing.T, path, container, name, command string, args ...string) {
	t.Helper()
	value, present, err := readPackApplyMCP([]byte(readFile(t, path)), packApplyMCP{path: path, container: container, name: name})
	if err != nil || !present {
		t.Fatalf("%s: expected server %s, got %v", path, name, err)
	}
	var launch struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if err := json.Unmarshal(value, &launch); err != nil {
		t.Fatal(err)
	}
	if launch.Command != command || !slices.Equal(launch.Args, args) {
		t.Errorf("launch in %s = %+v, want %s %v", path, launch, command, args)
	}
}

func TestPacksApply_PreservesJSONThroughApplyRepeatAndRemove(t *testing.T) {
	makePackApplyFixture(t, false)
	const native = ".mcp.json"
	writeFile(t, native, packApplyOtherServer)

	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	wantPackApplyLaunch(t, native, "mcpServers", "other", "fixture-other")
	wantPackApplyLaunch(t, native, "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
	beforeRepeat := snapshotFiles(t, native, appliedPackPath(packApplyFixtureName))
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	for path, before := range beforeRepeat {
		if got := readFile(t, path); got != before {
			t.Errorf("repeat changed %s", path)
		}
	}
	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	if got := readFile(t, native); got != packApplyOtherServer {
		t.Errorf("remove left %q, want %q", got, packApplyOtherServer)
	}
	mustNotExist(t, appliedPackPath(packApplyFixtureName), "agnostic-ai.yaml", ".gitignore", ".agnostic-ai/packs")
}

func TestPacksApply_RemovesSharedMCPFileOnlyAfterLastOwningPack(t *testing.T) {
	const native = ".mcp.json"
	const otherName = "second-pack"
	const otherSource = "./fixture/second-pack"
	for _, test := range []struct {
		name        string
		first, last string
		preexisting bool
	}{
		{"creator first", packApplyFixtureName, otherName, false},
		{"creator last", otherName, packApplyFixtureName, false},
		{"existing empty file", packApplyFixtureName, otherName, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			makePackApplyFixture(t, false)
			writeFile(t, filepath.Join(otherSource, "mcps", "demo.yaml"), "name: second-demo\ncommand: fixture-second\n")
			const original = "{}\r\n"
			if test.preexisting {
				writeFile(t, native, original)
			}
			runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
			runPackApplyFixture(t, otherSource, "--targets", "claude")
			runPackApplyFixture(t, test.first, "--remove")
			if test.last == otherName {
				wantPackApplyLaunch(t, native, "mcpServers", "second-demo", "fixture-second")
			} else {
				wantPackApplyLaunch(t, native, "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
			}
			runPackApplyFixture(t, test.last, "--remove")
			if test.preexisting {
				if got := readFile(t, native); got != original {
					t.Errorf("remove left %q, want %q", got, original)
				}
			} else {
				mustNotExist(t, native)
			}
		})
	}
}

func TestPacksApply_RefusesABareCopilotCLIFile(t *testing.T) {
	makePackApplyFixture(t, false)
	const native = ".github/mcp.json"
	const before = `{"other":{"command":"fixture-other"}}`
	writeFile(t, native, before)

	if out, err := runCLI(t, "packs", "apply", packApplyFixtureSource, "--targets", "copilot"); err == nil ||
		!strings.Contains(err.Error(), native) || !strings.Contains(err.Error(), "mcpServers") {
		t.Errorf("expected a refusal naming the file and expected object, got %v\n%s", err, out)
	}
	if got := readFile(t, native); got != before {
		t.Errorf("refused apply changed %s: %q", native, got)
	}
	mustNotExist(t, appliedPackPath(packApplyFixtureName))
}

func TestPacksApply_LeavesARecreatedFileAndContainer(t *testing.T) {
	makePackApplyFixture(t, false)
	const native = ".mcp.json"
	const recreated = "{\r\n  \"mcpServers\": { }\r\n}\r\n"
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	writeFile(t, native, recreated)

	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	if got := readFile(t, native); got != recreated {
		t.Errorf("remove left %q, want %q", got, recreated)
	}
}

func TestPacksApply_LeavesAnEqualUnownedServerAlone(t *testing.T) {
	makePackApplyFixture(t, false)
	const native = ".mcp.json"
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	preexisting := readFile(t, native)
	if err := os.Remove(appliedPackPath(packApplyFixtureName)); err != nil {
		t.Fatal(err)
	}

	out := runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	if !strings.Contains(out, "present") {
		t.Errorf("missing already-present result: %s", out)
	}
	runPackApplyFixture(t, packApplyFixtureSource, "--remove")
	if got := readFile(t, native); got != preexisting {
		t.Errorf("unowned server changed: %q, want %q", got, preexisting)
	}
	mustNotExist(t, appliedPackPath(packApplyFixtureName))
}

func TestPacksApply_ForceReplacesOnlyTheNamedServer(t *testing.T) {
	makePackApplyFixture(t, false)
	const native = ".mcp.json"
	const before = `{"mcpServers":{"library-demo":{"command":"fixture-old"}, "other":{"command":"fixture-other"}}}`
	writeFile(t, native, before)

	if out, err := runCLI(t, "packs", "apply", packApplyFixtureSource, "--targets", "claude"); err == nil || !strings.Contains(err.Error(), native) {
		t.Errorf("expected a conflict naming %s, got %v\n%s", native, err, out)
	}
	if got := readFile(t, native); got != before {
		t.Errorf("refused apply changed %s", native)
	}
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude", "--force")
	wantPackApplyLaunch(t, native, "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
	wantPackApplyLaunch(t, native, "mcpServers", "other", "fixture-other")
}

func TestPacksApply_WritesCodexCursorAndSkillAssets(t *testing.T) {
	makePackApplyFixture(t, true)
	const codex = ".codex/config.toml"
	const original = "# Keep this note\r\n[features]\r\nmode = 'safe'   # Keep this spacing"
	writeFile(t, codex, original)

	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude,codex,cursor")
	if got := readFile(t, codex); !strings.HasPrefix(got, original) {
		t.Errorf("changed the existing Codex table: %q", got)
	}
	wantPackApplyLaunch(t, codex, "mcp_servers", packApplyFixtureMCP, "fixture-program", "show")
	wantPackApplyLaunch(t, ".cursor/mcp.json", "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
	for _, target := range []string{".claude/skills", ".agents/skills", ".cursor/skills"} {
		skill := filepath.Join(target, "guide")
		if got := readFile(t, filepath.Join(skill, "SKILL.md")); !strings.Contains(got, "Read the reference.") {
			t.Errorf("skill did not reach %s: %q", target, got)
		}
		if got := readFile(t, filepath.Join(skill, "references", "sample.txt")); got != "reference text\n" {
			t.Errorf("asset in %s = %q", target, got)
		}
	}
	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	if got := readFile(t, codex); got != original {
		t.Errorf("remove changed the existing Codex table: %q", got)
	}
	mustNotExist(t, ".mcp.json", ".cursor/mcp.json", ".claude/skills/guide", ".agents/skills/guide", ".cursor/skills/guide")
}

func TestPacksApply_DryRunReportsLaunchAndWritesNothing(t *testing.T) {
	makePackApplyFixture(t, true)
	out := runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude", "--dry-run", "--json")
	var report struct {
		DryRun  bool                    `json:"dryRun"`
		Targets []packApplyTargetReport `json:"targets"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, out)
	}
	if !report.DryRun || len(report.Targets) != 1 || report.Targets[0].Target != "claude" {
		t.Fatalf("unexpected preview: %+v", report)
	}
	if !slices.ContainsFunc(report.Targets[0].Entries, func(entry packApplyAction) bool {
		return entry.Name == packApplyFixtureMCP && entry.Command == "fixture-program" && slices.Equal(entry.Args, []string{"show"})
	}) {
		t.Errorf("missing launch preview: %s", out)
	}
	mustNotExist(t, ".mcp.json", ".claude", ".agnostic-ai", ".gitignore", "agnostic-ai.yaml")
}

func TestPacksApply_RefusesAConfiguredProject(t *testing.T) {
	makePackApplyFixture(t, false)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".mcp.json", packApplyOtherServer)
	if _, err := runCLI(t, "packs", "apply", packApplyFixtureSource, "--targets", "claude"); err == nil || !strings.Contains(err.Error(), "agnostic-ai packs add") {
		t.Errorf("expected a configured-project refusal with packs add guidance, got %v", err)
	}
	if got := readFile(t, ".mcp.json"); got != packApplyOtherServer {
		t.Errorf("refused apply changed the native file: %q", got)
	}
	mustNotExist(t, ".agnostic-ai", ".gitignore")
}

func TestUse_AdoptsUnrelatedEntriesAndDefersSyncWhileAppliedEntriesRemain(t *testing.T) {
	makePackApplyFixture(t, true)
	writeFile(t, ".mcp.json", packApplyOtherServer)
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	before := snapshotFiles(t, ".mcp.json", appliedPackPath(packApplyFixtureName), ".claude/skills/guide/SKILL.md", ".claude/skills/guide/references/sample.txt")

	var previewOutput string
	var previewErr error
	preview := captureStdout(t, func() { previewOutput, previewErr = runCLI(t, "use", "claude", "--dry-run") })
	if previewErr != nil {
		t.Fatalf("preview adoption: %v\n%s\n%s", previewErr, previewOutput, preview)
	}
	wantPackAdoptionSteps(t, preview)
	otherSpec := filepath.Join(".agnostic-ai", "mcps", "other.yaml")
	if !strings.Contains(preview, "would create agnostic-ai.yaml") || !strings.Contains(preview, otherSpec) || strings.Contains(preview, "sync plan:") {
		t.Errorf("expected config and import plans with deferred sync:\n%s", preview)
	}
	assertPackAdoptionFiles(t, before)
	mustNotExist(t, "agnostic-ai.yaml", ".gitignore", ".agnostic-ai/mcps", ".agnostic-ai/skills", ledger.StateFilePath("."))

	out, err := runCLI(t, "use", "claude")
	if err != nil {
		t.Fatalf("adopt existing project: %v\n%s", err, out)
	}
	wantPackAdoptionSteps(t, out)
	assertPackAdoptionFiles(t, before)
	if got := readFile(t, "agnostic-ai.yaml"); !strings.Contains(got, "claude") {
		t.Errorf("adoption did not configure Claude: %s", got)
	}
	if got := readFile(t, otherSpec); !strings.Contains(got, "fixture-other") {
		t.Errorf("adoption did not import the unrelated server: %s", got)
	}
	mustNotExist(t, ".agnostic-ai/mcps/library-demo.yaml", ".agnostic-ai/skills/guide")

	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	if got := readFile(t, ".mcp.json"); got != packApplyOtherServer {
		t.Errorf("pack removal changed the unrelated server: %q", got)
	}
	if out, err := runCLI(t, "packs", "add", packApplyFixtureSource); err != nil {
		t.Fatalf("install pack after adoption: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync after installing pack: %v\n%s", err, out)
	}
	wantPackApplyLaunch(t, ".mcp.json", "mcpServers", "other", "fixture-other")
	wantPackApplyLaunch(t, ".mcp.json", "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
}

func wantPackAdoptionSteps(t *testing.T, output string) {
	t.Helper()
	for _, step := range []string{"Sync deferred", "agnostic-ai packs apply --remove sample-pack", "agnostic-ai packs add", "agnostic-ai sync"} {
		if !strings.Contains(output, step) {
			t.Errorf("missing %q in adoption output:\n%s", step, output)
		}
	}
}

func assertPackAdoptionFiles(t *testing.T, expected map[string]string) {
	t.Helper()
	for path, want := range expected {
		if got := readFile(t, path); got != want {
			t.Errorf("adoption changed %s", path)
		}
	}
}

func TestUse_AdoptsAroundALiveAppliedSkillAfterTheServerIsGone(t *testing.T) {
	makePackApplyFixture(t, true)
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	writeFile(t, ".mcp.json", packApplyOtherServer)
	const skill = ".claude/skills/guide/SKILL.md"
	before := snapshotFiles(t, ".mcp.json", skill)
	out, err := runCLI(t, "use", "claude")
	if err != nil {
		t.Fatalf("adopt with an applied skill: %v\n%s", err, out)
	}
	wantPackAdoptionSteps(t, out)
	assertPackAdoptionFiles(t, before)
	mustNotExist(t, ".agnostic-ai/skills/guide")
}

func TestUse_AdoptsWhenTheAppliedPackDirectoryIsEmpty(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.MkdirAll(appliedPacksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".mcp.json", packApplyOtherServer)
	if out, err := runCLI(t, "use", "claude"); err != nil {
		t.Fatalf("use: %v\n%s", err, out)
	}
	wantPackApplyLaunch(t, ".mcp.json", "mcpServers", "other", "fixture-other")
}

func TestUse_AdoptsAnEditedServerThatThePackNoLongerOwns(t *testing.T) {
	makePackApplyFixture(t, false)
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	const edited = `{"mcpServers":{"library-demo":{"command":"fixture-edited"},"other":{"command":"fixture-other"}}}`
	writeFile(t, ".mcp.json", edited)
	if out, err := runCLI(t, "use", "claude"); err != nil {
		t.Fatalf("use with an edited server: %v\n%s", err, out)
	}
	wantPackApplyLaunch(t, ".mcp.json", "mcpServers", packApplyFixtureMCP, "fixture-edited")
	wantPackApplyLaunch(t, ".mcp.json", "mcpServers", "other", "fixture-other")
}

func TestPacksApply_RemovesOwnedEntriesAfterAConfigIsAdded(t *testing.T) {
	makePackApplyFixture(t, false)
	writeFile(t, ".mcp.json", packApplyOtherServer)
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "claude")
	const config = "version: 1\ntargets: [claude]\n"
	writeFile(t, "agnostic-ai.yaml", config)

	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	if got := readFile(t, ".mcp.json"); got != packApplyOtherServer {
		t.Errorf("remove left %q, want %q", got, packApplyOtherServer)
	}
	if got := readFile(t, "agnostic-ai.yaml"); got != config {
		t.Errorf("remove altered the project config: %q", got)
	}
	mustNotExist(t, appliedPackPath(packApplyFixtureName), ".gitignore", ledger.StateFilePath("."))
}
