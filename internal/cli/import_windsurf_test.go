package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// TestImportWindsurf_RoundTripFixedPoint emits a bundle to windsurf,
// wipes the source specs, imports the emitted tree back, then
// re-emits. The second emit must byte-match the first: import
// reconstructs rules and agents (from `.devin/rules/`, reclassified by
// filename prefix), skills (from `.agents/skills/`, the shared
// cross-tool SKILL.md folder tree Devin Desktop scans), and MCP
// servers (from `.devin/mcp_config.json`'s `mcpServers` map, one
// stdio and one url-only entry so the url-implies-http inference
// round-trips too).
func TestImportWindsurf_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "reviewer.md"),
		"---\nname: reviewer\n---\n\nagent body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "fs.yaml"),
		"name: fs\ncommand: npx\nargs: [\"-y\", \"@modelcontextprotocol/server-filesystem\"]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "linear.yaml"),
		"name: linear\ntype: http\nurl: https://mcp.linear.app\nheaders:\n  Authorization: Bearer ${LINEAR_TOKEN}\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "fmt.yaml"),
		"name: fmt\nevent: PostToolUse\nmatcher: exec\ncommand: gofmt -w\n")

	execCLI(t, "sync", "-t", "windsurf")
	first := snapshotEmitted(t, dir)
	if _, ok := first[".agents/skills/my-skill/SKILL.md"]; !ok {
		t.Fatalf("first emit produced no skill folder: %v", keys(first))
	}
	if _, ok := first[".devin/rules/r1.md"]; !ok {
		t.Fatalf("first emit produced no rule file: %v", keys(first))
	}
	if body, ok := first[".devin/mcp_config.json"]; !ok {
		t.Fatalf("first emit produced no mcp file: %v", keys(first))
	} else if !strings.Contains(body, `"transport": "http"`) {
		t.Fatalf("first emit's mcp file missing transport: http:\n%s", body)
	}
	if body, ok := first[".devin/hooks.v1.json"]; !ok {
		t.Fatalf("first emit produced no hooks file: %v", keys(first))
	} else {
		var doc map[string]any
		if err := json.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatalf("hooks.v1.json is not valid json: %v\n%s", err, body)
		}
		if _, wrapped := doc["hooks"]; wrapped {
			t.Fatalf("hooks.v1.json must not carry a top-level hooks wrapper key:\n%s", body)
		}
		if _, ok := doc["PostToolUse"]; !ok {
			t.Fatalf("expected PostToolUse at the top level:\n%s", body)
		}
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "windsurf")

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
	fs := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "fs.yaml"))
	if !strings.Contains(fs, "command: npx") {
		t.Errorf("stdio mcp not reconstructed:\n%s", fs)
	}
	linear := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "linear.yaml"))
	if !strings.Contains(linear, "url: https://mcp.linear.app") || !strings.Contains(linear, "type: http") {
		t.Errorf("http mcp not reconstructed with type (renamed from Devin's own transport key):\n%s", linear)
	}
	if strings.Contains(linear, "transport:") {
		t.Errorf("Devin's transport key must not survive into the internal spec's own type meta:\n%s", linear)
	}
	hookPath := findOneHookFile(t, filepath.Join(dir, ".agnostic-ai", "hooks"), "posttooluse")
	hook := readFile(t, hookPath)
	for _, want := range []string{"event: PostToolUse", "matcher: exec", "command: gofmt -w"} {
		if !strings.Contains(hook, want) {
			t.Errorf("hook not reconstructed, missing %q:\n%s", want, hook)
		}
	}

	execCLI(t, "sync", "-t", "windsurf")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
}

// `triggers: [user]` alone imports as disable-model-invocation; see
// TestImport_ReadsTheToolsUserOnlyFieldBackAsDisableModelInvocation.
func TestImportWindsurf_PreservesSkillTriggersUnderTargetMeta(t *testing.T) {
	values := map[string][]any{
		"model-only": {"model"},
		"both":       {"user", "model"},
	}
	for name, triggers := range values {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [windsurf]\noutputs:\n  windsurf:\n    skills-dir: .devin/skills\n")
			native := "---\nname: " + name + "\ndescription: " + name + "\ntriggers:\n"
			var nativeSb162 strings.Builder
			for _, trigger := range triggers {
				nativeSb162.WriteString("  - " + trigger.(string) + "\n")
			}
			native += nativeSb162.String()
			native += "---\n\nSkill body.\n"
			writeFile(t, filepath.Join(".devin", "skills", name, "SKILL.md"), native)

			execCLI(t, "import", "windsurf")
			source := readFile(t, filepath.Join(".agnostic-ai", "skills", name, "SKILL.md"))
			meta, _ := textedit.SplitMdcFrontmatter([]byte(source))
			if _, exists := meta["triggers"]; exists {
				t.Fatalf("native triggers must not stay portable at top level:\n%s", source)
			}
			targetMeta, ok := meta["x-windsurf"].(map[string]any)
			if !ok || !reflect.DeepEqual(targetMeta["triggers"], triggers) {
				t.Fatalf("x-windsurf.triggers = %#v, want %#v", targetMeta["triggers"], triggers)
			}

			execCLI(t, "sync", "-t", "windsurf")
			emitted := readFile(t, filepath.Join(".devin", "skills", name, "SKILL.md"))
			emittedMeta, _ := textedit.SplitMdcFrontmatter([]byte(emitted))
			if !reflect.DeepEqual(emittedMeta["triggers"], triggers) {
				t.Errorf("emitted triggers = %#v, want %#v\n%s", emittedMeta["triggers"], triggers, emitted)
			}
			if _, exists := emittedMeta["x-windsurf"]; exists {
				t.Errorf("target namespace leaked into native skill:\n%s", emitted)
			}
		})
	}
}

// TestImportWindsurf_MCPTransportKeyRenamesToType covers a
// hand-authored `.devin/mcp_config.json` that spells the SSE legacy
// transport explicitly: Devin's own field is `transport`, so the
// importer must rename it to the `type` key every other importer and
// adapter reads, not carry the literal `transport` key into the spec.
func TestImportWindsurf_MCPTransportKeyRenamesToType(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".devin", "mcp_config.json"), `{
  "mcpServers": {
    "legacy": {
      "url": "https://mcp.example.test/sse",
      "transport": "sse"
    }
  }
}
`)

	execCLI(t, "import", "windsurf")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "legacy.yaml"))
	if !strings.Contains(got, "type: sse") {
		t.Errorf("expected transport: sse to import as type: sse, got:\n%s", got)
	}
	if strings.Contains(got, "transport:") {
		t.Errorf("Devin's own transport key must not survive into the spec, got:\n%s", got)
	}
}

// TestImportWindsurf_MCPDisabledToolsAndOAuthScopesRoundTrip covers
// import followed by sync: Devin's `disabledTools` and `oauthScopes`
// lists must survive into the spec and back into the native file.
func TestImportWindsurf_MCPDisabledToolsAndOAuthScopesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".devin", "mcp_config.json"), `{
  "mcpServers": {
    "gh": {
      "url": "https://mcp.example.test/mcp",
      "transport": "http",
      "oauthScopes": ["repo"],
      "disabledTools": ["delete_repo"]
    },
    "fs": {
      "command": "npx",
      "args": ["x"],
      "disabledTools": ["write_file"]
    }
  }
}
`)

	execCLI(t, "import", "windsurf")
	execCLI(t, "sync")

	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, ".devin", "mcp_config.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ server, key, want string }{
		{"gh", "oauthScopes", "[repo]"},
		{"gh", "disabledTools", "[delete_repo]"},
		{"fs", "disabledTools", "[write_file]"},
	} {
		if got := fmt.Sprint(doc.MCPServers[c.server][c.key]); got != c.want {
			t.Errorf("%s.%s after import and sync = %s, want %s", c.server, c.key, got, c.want)
		}
	}
}

// TestImportWindsurf_LegacyFlatSkillStillImports covers a project
// synced before skills moved to the shared `.agents/skills/` tree: a
// flat `.devin/rules/skill-<name>.md` still round-trips as a skill.
func TestImportWindsurf_LegacyFlatSkillStillImports(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".devin", "rules", "skill-legacy.md"),
		"# Skill: legacy\n\nlegacy skill body\n")

	execCLI(t, "import", "windsurf")

	got := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "legacy.md"))
	if !strings.Contains(got, "legacy skill body") {
		t.Errorf("legacy flat skill not imported:\n%s", got)
	}
}

// TestImportWindsurf_KnownSourceWiredIn guards the wiring: windsurf
// moved off the inline windsurfImportDir switch in runImport onto its
// own dedicated importer and must stay a known source.
// TestImportWindsurf_ReadsScopedRulesDirs covers the import half of
// #628: a rules dir sitting in a project sub-directory imports back to
// a scoped spec, not to a flat one.
func TestImportWindsurf_ReadsScopedRulesDirs(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".devin", "rules", "root.md"), "# root\n\nroot body\n")
	writeFile(t, filepath.Join(dir, "backend", ".devin", "rules", "auth.md"), "# auth\n\nauth body\n")
	writeFile(t, filepath.Join(dir, "backend", "api", ".devin", "rules", "limits.md"), "# limits\n\nlimits body\n")
	writeFile(t, filepath.Join(dir, "backend", ".devin", "rules", "agent-delta.md"), "# Agent: delta\n\ndelta body\n")

	execCLI(t, "import", "windsurf")

	for _, p := range []string{
		".agnostic-ai/rules/root.md",
		".agnostic-ai/rules/backend/auth.md",
		".agnostic-ai/rules/backend/api/limits.md",
		".agnostic-ai/agents/backend/delta.md",
	} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing imported spec %s: %v", p, err)
		}
	}
}

func TestImportWindsurf_NestedNativeGlobsKeepPlacement(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	nativePath := filepath.Join(dir, "backend", ".devin", "rules", "style.md")
	writeFile(t, nativePath, "---\ntrigger: glob\nglobs: ['*.go']\n---\n\nGo style.\n")
	execCLI(t, "import", "windsurf")
	imported := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "backend", "style.md"))
	meta, _ := textedit.SplitMdcFrontmatter([]byte(imported))
	if _, portable := meta["globs"]; portable {
		t.Errorf("native selector became portable: %s", imported)
	}
	native, _ := meta["x-windsurf"].(map[string]any)
	if !reflect.DeepEqual(native["globs"], []any{"*.go"}) {
		t.Errorf("native globs = %#v, want [*.go]", native["globs"])
	}
	execCLI(t, "sync")
	if _, err := os.Stat(filepath.Join(dir, ".devin", "rules", "style.md")); !os.IsNotExist(err) {
		t.Errorf("unexpected root rule: %v", err)
	}
	emitted := readFile(t, nativePath)
	meta, _ = textedit.SplitMdcFrontmatter([]byte(emitted))
	if !reflect.DeepEqual(meta["globs"], []any{"*.go"}) {
		t.Errorf("emitted globs = %#v, want [*.go]", meta["globs"])
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
	execCLI(t, "import", "windsurf", "--overwrite")
	execCLI(t, "sync", "--check")
}

func TestImportWindsurf_TriggerBecomesAlwaysApply(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	writeFile(t, filepath.Join(dir, ".devin", "rules", "globbed.md"),
		"---\ndescription: Test conventions\nglobs: '**/*.test.ts'\ntrigger: glob\n---\n\n# globbed\n\nglobbed body\n")
	writeFile(t, filepath.Join(dir, ".devin", "rules", "always.md"),
		"---\ntrigger: always_on\n---\n\n# always\n\nalways body\n")

	execCLI(t, "import", "windsurf")

	globbed := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "globbed.md"))
	for _, want := range []string{"alwaysApply: false", "globs: '**/*.test.ts'", "description: Test conventions"} {
		if !strings.Contains(globbed, want) {
			t.Errorf("imported globbed.md missing %q:\n%s", want, globbed)
		}
	}
	if strings.Contains(globbed, "trigger:") {
		t.Errorf("imported globbed.md kept the target-native trigger key:\n%s", globbed)
	}
	always := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "always.md"))
	if !strings.Contains(always, "alwaysApply: true") {
		t.Errorf("imported always.md missing alwaysApply: true:\n%s", always)
	}
}

func TestImportWindsurf_KnownSourceWiredIn(t *testing.T) {
	if !importer.IsKnownImportSource("windsurf") {
		t.Error("windsurf should be a known import source")
	}
	sources := importSources()
	if !strings.Contains(sources, "windsurf") {
		t.Errorf("importSources() missing %q: %s", "windsurf", sources)
	}
}

// skipUnlessCanDenyDirReads skips a test that relies on chmod 0o000
// actually blocking a directory read: Windows ignores the Unix mode
// bits, and root ignores them too, so the test's own precondition
// would be silently false rather than exercising the unreadable-dir
// path.
func skipUnlessCanDenyDirReads(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0o000 does not deny directory reads on windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores mode 0o000")
	}
}

func TestImportWindsurf_RemovedTriggersRespectFolderWriters(t *testing.T) {
	for _, tc := range []struct {
		name, targets, outputs, native string
		shared                         bool
	}{
		{name: "sole default writer", targets: "windsurf, claude", native: ".agents/skills"},
		{name: "dedicated native folder", targets: "windsurf, codex", outputs: "  windsurf:\n    skills-dir: .devin/skills\n", native: ".devin/skills"},
		{name: "custom dedicated folder", targets: "windsurf, codex", outputs: "  windsurf:\n    skills-dir: custom/skills\n", native: "custom/skills"},
		{name: "shared default folder", targets: "windsurf, codex", native: ".agents/skills", shared: true},
		{name: "shared custom folder", targets: "windsurf, zed", outputs: "  windsurf:\n    skills-dir: .devin/skills\n  zed:\n    skills-dir: .devin/skills/./\n", native: ".devin/skills", shared: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			cfg := "version: 1\ntargets: [" + tc.targets + "]\n"
			if tc.outputs != "" {
				cfg += "outputs:\n" + tc.outputs
			}
			writeFile(t, "agnostic-ai.yaml", cfg)
			const source = ".agnostic-ai/skills/ship/SKILL.md"
			writeFile(t, source, "---\nname: ship\ndescription: Ships.\ndisable-model-invocation: true\n---\n\nShip it.\n")
			execCLI(t, "sync")
			native := filepath.Join(tc.native, "ship/SKILL.md")
			body := readFile(t, native)
			writeFile(t, native, strings.Replace(body, "triggers:\n  - user\n", "", 1))
			execCLI(t, "import", "windsurf", "--overwrite")
			meta, _ := textedit.SplitMdcFrontmatter([]byte(readFile(t, source)))
			if meta["disable-model-invocation"] != true {
				t.Errorf("portable restriction lost: %#v", meta)
			}
			custom, _ := meta["x-windsurf"].(map[string]any)
			if tc.shared {
				if _, set := custom["disable-model-invocation"]; set {
					t.Errorf("shared file lifted restriction: %#v", meta)
				}
			} else if custom["disable-model-invocation"] != false {
				t.Errorf("want Windsurf-only permission: %#v", meta)
			}
			execCLI(t, "sync")
			if got := readFile(t, native); strings.Contains(got, "triggers:") {
				t.Errorf("removed triggers restored:\n%s", got)
			}
			execCLI(t, "sync", "--check")
			execCLI(t, "import", "windsurf", "--overwrite")
			execCLI(t, "sync", "--check")
		})
	}
}

func TestImportWindsurf_RemovedScopedInvocationFieldsStayRemoved(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [windsurf, claude]\n")
	const source = ".agnostic-ai/skills/ship/SKILL.md"
	writeFile(t, source, "---\nname: ship\ndescription: Ships.\nx-windsurf:\n  description: Ships in Devin.\n  disable-model-invocation: true\n---\n\nShip it.\n")
	execCLI(t, "sync")
	const native = ".agents/skills/ship/SKILL.md"
	body := readFile(t, native)
	body = strings.Replace(body, "triggers:\n  - user\n", "", 1)
	body = strings.Replace(body, "disable-model-invocation: true\n", "", 1)
	writeFile(t, native, body)
	execCLI(t, "import", "windsurf", "--overwrite")
	execCLI(t, "sync")
	if got := readFile(t, native); strings.Contains(got, "triggers:") || strings.Contains(got, "disable-model-invocation: true") {
		t.Errorf("restored restriction:\n%s", got)
	}
	execCLI(t, "sync", "--check")
}

func TestImportWindsurf_PreservesAgentMaxNesting(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	path := filepath.Join(dir, ".devin/agents/planner.md")
	writeFile(t, path, "---\nname: planner\ndescription: Plan work\nmax-nesting: 3\n---\n\nPlan work.\n")
	execCLI(t, "import", "windsurf")
	execCLI(t, "sync", "-t", "windsurf")
	if got := readFile(t, path); !strings.Contains(got, "max-nesting: 3") {
		t.Errorf("max-nesting dropped after import and sync: %s", got)
	}
	execCLI(t, "sync", "--check", "-t", "windsurf")
	execCLI(t, "lint")
	writeFile(t, path, "---\nname: planner\ndescription: Plan work\n---\n\nPlan work.\n")
	execCLI(t, "import", "windsurf")
	execCLI(t, "sync", "-t", "windsurf")
	if got := readFile(t, path); strings.Contains(got, "max-nesting") {
		t.Errorf("deleted native field returned: %s", got)
	}
}

func TestImportWindsurf_AgentScopedKeysDropOneAtATime(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	path := filepath.Join(dir, ".devin/agents/planner.md")
	resync := func(native string) string {
		writeFile(t, path, native)
		execCLI(t, "import", "windsurf")
		execCLI(t, "sync", "-t", "windsurf")
		return readFile(t, path)
	}
	got := resync("---\nname: planner\ndescription: Plan work\nallowed-tools: [read, custom_tool]\nmax-nesting: 3\n---\n\nPlan work.\n")
	for _, want := range []string{"max-nesting: 3", "custom_tool"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %s", want, got)
		}
	}
	got = resync("---\nname: planner\ndescription: Plan work\nallowed-tools: [read, custom_tool]\n---\n\nPlan work.\n")
	if strings.Contains(got, "max-nesting") || !strings.Contains(got, "custom_tool") {
		t.Errorf("removing max-nesting alone must keep allowed-tools: %s", got)
	}
	got = resync("---\nname: planner\ndescription: Plan work\n---\n\nPlan work.\n")
	if strings.Contains(got, "max-nesting") || strings.Contains(got, "custom_tool") {
		t.Errorf("removing every native key must drop them all: %s", got)
	}
}
