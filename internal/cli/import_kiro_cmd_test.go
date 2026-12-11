package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// execCLI drives one agnostic-ai command in-process, failing the test on
// error. Output is expected to be silenced by the caller.
func execCLI(t *testing.T, args ...string) {
	t.Helper()
	root := NewRootCmd("test")
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
}

// snapshotEmitted reads every emitted file under root (skipping the
// `.agnostic-ai/` source tree and agnostic-ai.yaml) into a map keyed by
// slash-form relative path, so two syncs can be compared for a
// round-trip fixed point.
func snapshotEmitted(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "agnostic-ai.yaml" || strings.HasPrefix(rel, ".agnostic-ai/") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// assertEmittedEqual fails the test when two emitted-tree snapshots
// differ, naming the first offending path.
func assertEmittedEqual(t *testing.T, want, got map[string]string) {
	t.Helper()
	for rel, wantBody := range want {
		gotBody, ok := got[rel]
		if !ok {
			t.Errorf("re-emit dropped %s", rel)
			continue
		}
		if gotBody != wantBody {
			t.Errorf("re-emit diverged at %s\n--- first ---\n%s\n--- second ---\n%s",
				rel, wantBody, gotBody)
		}
	}
	for rel := range got {
		if _, ok := want[rel]; !ok {
			t.Errorf("re-emit added %s", rel)
		}
	}
}

func TestImportKiro_MCPOrganizationSignInModesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [kiro]\n")
	nativePath := filepath.FromSlash(".kiro/settings/mcp.json")
	writeFile(t, nativePath, `{"mcpServers":{
  "org":{"type":"http","url":"https://example.test/organization","oauth":{"mode":"enterprise"}},
  "negotiated":{"type":"http","url":"https://example.test/negotiated","oauth":{"mode":"auto"}},
  "browser":{"type":"http","url":"https://example.test/browser","oauth":{"mode":"browser","oauthScopes":[]}}
}}`)
	var want map[string]any
	if err := json.Unmarshal([]byte(readFile(t, nativePath)), &want); err != nil {
		t.Fatal(err)
	}

	execCLI(t, "import", "kiro")
	execCLI(t, "sync")
	var got map[string]any
	if err := json.Unmarshal([]byte(readFile(t, nativePath)), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("native MCP config after import and sync = %#v, want %#v", got, want)
	}
	execCLI(t, "sync", "--check")
}

// TestImportKiro_RoundTripFixedPoint emits a kit-sink bundle to kiro,
// wipes the source specs, imports the emitted tree back, then re-emits.
// The second emit must byte-match the first: import reconstructs every
// spec the kiro adapter can carry.
func TestImportKiro_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r-go.md"),
		"---\nname: r-go\nglobs: \"**/*.go\"\n---\n\nGo rule body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r-always.md"),
		"---\nname: r-always\n---\n\nAlways rule body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "my-agent.md"),
		"---\nname: my-agent\nx-kiro:\n  name: Display Agent\n---\n\nAgent body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "stdio-server.yaml"),
		"name: stdio-server\ncommand: npx\nargs:\n  - -y\n  - \"@modelcontextprotocol/server-filesystem\"\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "http-server.yaml"),
		"name: http-server\ntype: http\nurl: https://example.test/mcp\n")

	execCLI(t, "sync", "-t", "kiro")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".kiro/steering/r-go.md"]; !ok {
		t.Fatalf("first emit produced no kiro steering files: %v", keys(first))
	}
	if _, ok := first[".kiro/agents/my-agent.md"]; !ok {
		t.Fatalf("first emit produced no native kiro agent file: %v", keys(first))
	}
	if _, ok := first[".kiro/skills/my-skill/SKILL.md"]; !ok {
		t.Fatalf("first emit produced no native kiro skill file: %v", keys(first))
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "kiro")

	// Rules: fileMatch -> globs, always -> unscoped.
	rGo := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r-go.md"))
	if !strings.Contains(rGo, "globs:") || !strings.Contains(rGo, "**/*.go") {
		t.Errorf("r-go rule lost its glob on import:\n%s", rGo)
	}
	if !strings.Contains(rGo, "Go rule body here.") {
		t.Errorf("r-go rule lost its body:\n%s", rGo)
	}
	rAlways := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r-always.md"))
	if strings.Contains(rAlways, "globs:") {
		t.Errorf("always rule should be unscoped (no globs):\n%s", rAlways)
	}
	// Agent round-trips through the native `.kiro/agents/` surface. The
	// filename remains the canonical identity.
	agent := readFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "my-agent.md"))
	if !strings.Contains(agent, "Agent body here.") || !strings.Contains(agent, "x-kiro:") || !strings.Contains(agent, "name: Display Agent") {
		t.Errorf("agent not reconstructed:\n%s", agent)
	}
	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "description: An example skill") {
		t.Errorf("skill lost its description:\n%s", skill)
	}
	// MCP: mcpServers stdio (no type) + http (type http).
	stdio := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "stdio-server.yaml"))
	if !strings.Contains(stdio, "command: npx") {
		t.Errorf("stdio mcp not reconstructed:\n%s", stdio)
	}
	httpMCP := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "http-server.yaml"))
	if !strings.Contains(httpMCP, "type: http") || !strings.Contains(httpMCP, "url: https://example.test/mcp") {
		t.Errorf("http mcp not reconstructed:\n%s", httpMCP)
	}

	execCLI(t, "sync", "-t", "kiro")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
}

// TestImportKiro_NativeSkillFolderWinsOverLegacySteeringFile covers a
// project carrying both the pre-#642 flattened
// `.kiro/steering/skill-<name>.md` and the native
// `.kiro/skills/<name>/SKILL.md` for the same skill name: the native
// copy must win, since importSkillFolders runs after
// importKiroSteering (see importFromKiro).
func TestImportKiro_NativeSkillFolderWinsOverLegacySteeringFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".kiro", "steering", "skill-my-skill.md"),
		"---\ninclusion: auto\nname: my-skill\ndescription: stale\n---\n\nSTALE legacy body.\n")
	writeFile(t, filepath.Join(dir, ".kiro", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: current\n---\n\nCURRENT native body.\n")

	execCLI(t, "import", "kiro")

	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "CURRENT native body.") {
		t.Errorf("expected the native skill folder to win, got:\n%s", skill)
	}
	if strings.Contains(skill, "STALE") {
		t.Errorf("expected no trace of the legacy flattened body, got:\n%s", skill)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestImportKiro_SkipsOnDemandSteeringRules(t *testing.T) {
	for _, mode := range []string{"manual", "auto"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			var logged strings.Builder
			prev := logOut
			logOut = &logged
			defer func() { logOut = prev }()

			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
			writeFile(t, filepath.Join(dir, ".kiro", "steering", "troubleshooting.md"),
				"---\ninclusion: "+mode+"\ndescription: Debugging steps\n---\n\nTroubleshooting notes.\n")
			writeFile(t, filepath.Join(dir, ".kiro", "steering", "style.md"),
				"---\ninclusion: always\n---\n\nStyle rules.\n")

			execCLI(t, "import", "kiro")

			if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "rules", "troubleshooting.md")); !os.IsNotExist(err) {
				t.Errorf("expected the %s steering file to stay out of the always-on rules, stat err=%v", mode, err)
			}
			if !strings.Contains(readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "style.md")), "Style rules.") {
				t.Error("expected the always steering file to import as a rule")
			}
			if !strings.Contains(logged.String(), "troubleshooting.md") || !strings.Contains(logged.String(), "inclusion: "+mode) {
				t.Errorf("expected a skip note naming the file and its mode, got:\n%s", logged.String())
			}
		})
	}
}

func TestImportKiro_OnDemandSteeringWarnsWhenARuleWouldOverwriteIt(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	var logged strings.Builder
	prev := logOut
	logOut = &logged
	defer func() { logOut = prev }()

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "troubleshooting.md"), "---\nname: troubleshooting\n---\n\nOld rule.\n")
	writeFile(t, filepath.Join(dir, ".kiro", "steering", "troubleshooting.md"),
		"---\ninclusion: manual\n---\n\nTroubleshooting notes.\n")

	execCLI(t, "import", "kiro")

	if !strings.Contains(logged.String(), "sync will overwrite it") {
		t.Errorf("expected a warning that the same-named rule overwrites the steering file, got:\n%s", logged.String())
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "troubleshooting.md")), "Old rule.") {
		t.Error("expected the existing rule source to stay untouched")
	}
}

const kiroNativeAgentFull = "---\nname: backend-dev\ndescription: Backend agent\ntools: [read, shell]\nexcludedTools: [knowledge]\nincludeMcpJson: true\nincludePowers: false\nresources:\n  - file://./ARCHITECTURE.md\n  - skill://backend-patterns\npermissions:\n  rules:\n    - capability: shell\n      match: [\"npm *\"]\n      effect: allow\nwelcomeMessage: Ready to work.\nhooks:\n  - name: git-status\n    trigger: SessionStart\n    action:\n      type: command\n      command: git status\n---\n\nBuild the backend.\n"

func TestImportKiro_PreservesNativeAgentFieldsAndDropsDeletedOnes(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	path := filepath.Join(dir, ".kiro/agents", "backend-dev.md")
	resync := func(native string) string {
		writeFile(t, path, native)
		execCLI(t, "import", "kiro")
		execCLI(t, "sync", "-t", "kiro")
		return readFile(t, path)
	}
	got := resync(kiroNativeAgentFull)
	for _, want := range []string{"excludedTools:", "includeMcpJson: true", "includePowers: false", "skill://backend-patterns", "capability: shell", "effect: allow", "welcomeMessage: Ready to work.", "trigger: SessionStart", "command: git status"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q after import and sync:\n%s", want, got)
		}
	}
	execCLI(t, "sync", "--check", "-t", "kiro")

	got = resync(strings.Replace(kiroNativeAgentFull, "excludedTools: [knowledge]\n", "", 1))
	if strings.Contains(got, "excludedTools") || !strings.Contains(got, "includeMcpJson: true") || !strings.Contains(got, "capability: shell") {
		t.Errorf("removing excludedTools alone must keep the rest:\n%s", got)
	}

	got = resync("---\nname: backend-dev\ndescription: Backend agent\ntools: [read, shell]\n---\n\nBuild the backend.\n")
	for _, gone := range []string{"excludedTools", "includeMcpJson", "includePowers", "resources", "permissions", "welcomeMessage", "hooks", "git status"} {
		if strings.Contains(got, gone) {
			t.Errorf("deleted native field %q returned:\n%s", gone, got)
		}
	}
}

func TestImportKiro_KeepsPortableHooksOnExistingSpec(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	specPath := filepath.Join(dir, ".agnostic-ai/agents/backend-dev.md")
	writeFile(t, specPath, "---\nname: backend-dev\ndescription: Backend agent\nhooks:\n  - name: portable-hook\n---\n\nBuild the backend.\n")
	writeFile(t, filepath.Join(dir, ".kiro/agents", "backend-dev.md"), "---\nname: backend-dev\ndescription: Backend agent\n---\n\nBuild the backend.\n")
	execCLI(t, "import", "kiro", "--overwrite")
	if got := readFile(t, specPath); !strings.Contains(got, "portable-hook") {
		t.Errorf("portable top-level hooks lost:\n%s", got)
	}
}

func TestImportKiro_NestedAndJSONAgentsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".kiro/agents", "team", "planner.md"), "---\ndescription: Plans.\n---\n\nPlan.\n")
	writeFile(t, filepath.Join(dir, ".kiro/agents", "reviewer.json"), `{"description":"Reviews.","prompt":"Review."}`)

	execCLI(t, "import", "kiro")
	planner := filepath.Join(dir, ".agnostic-ai", "agents", "team-planner.md")
	reviewer := filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md")
	firstPlanner, firstReviewer := readFile(t, planner), readFile(t, reviewer)

	execCLI(t, "sync", "-t", "kiro")
	for _, name := range []string{"team-planner.md", "reviewer.md"} {
		if got := readFile(t, filepath.Join(dir, ".kiro/agents", name)); !strings.Contains(got, "description:") {
			t.Errorf("sync wrote no %s:\n%s", name, got)
		}
	}
	execCLI(t, "sync", "-t", "kiro", "--check")

	execCLI(t, "import", "kiro", "--overwrite")
	if got := readFile(t, planner); got != firstPlanner {
		t.Errorf("re-import changed team-planner:\n%s\n---\n%s", firstPlanner, got)
	}
	if got := readFile(t, reviewer); got != firstReviewer {
		t.Errorf("re-import changed reviewer:\n%s\n---\n%s", firstReviewer, got)
	}
	execCLI(t, "sync", "-t", "kiro", "--check")
}

func TestImportKiro_ReimportSaysTheOriginalCanBeRemoved(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".kiro/agents", "team", "planner.md"), "---\ndescription: Plans.\n---\n\nPlan.\n")
	execCLI(t, "import", "kiro")
	execCLI(t, "sync", "-t", "kiro")
	log := captureLog(t)
	execCLI(t, "import", "kiro", "--overwrite")
	out := log.String()
	if !strings.Contains(out, "the original can be removed") {
		t.Errorf("missing remove note:\n%s", out)
	}
	if strings.Contains(out, "rename one of them") {
		t.Errorf("re-import asked to rename a synced copy:\n%s", out)
	}
}
