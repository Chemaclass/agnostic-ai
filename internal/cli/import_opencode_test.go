package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportFromOpencode_NoSources(t *testing.T) {
	dir := t.TempDir()
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, agnosticMainFile)); !os.IsNotExist(err) {
		t.Errorf("expected no AGNOSTIC_AI.md when no entry-point is present: %v", err)
	}
}

func TestImportFromOpencode_MirrorsAgentsMd(t *testing.T) {
	dir := t.TempDir()
	body := "# AGENTS.md\n\n## rule-a\n\nbody.\n"
	writeFile(t, filepath.Join(dir, opencodeEntryPointFile), body)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, agnosticMainFile))
	if err != nil {
		t.Fatalf("missing %s: %v", agnosticMainFile, err)
	}
	if string(got) != body {
		t.Errorf("AGNOSTIC_AI.md not byte-identical. got %q", got)
	}
	// A hand-written entry point imports as the shared body alone: slicing
	// it too would sync every section twice.
	if _, err := os.Stat(filepath.Join(dir, "rules", "rule-a.md")); !os.IsNotExist(err) {
		t.Errorf("hand-written sections should not also import as rules: %v", err)
	}
}

// A project synced before #623 keeps its rules at `.opencode/AGENTS.md`
// and has no root AGENTS.md until it re-syncs. Import must still find
// them there instead of returning nothing.
func TestImportFromOpencode_FallsBackToLegacyEntryPoint(t *testing.T) {
	dir := t.TempDir()
	body := "# AGENTS.md\n\n## legacy-rule\n\nold body.\n"
	writeFile(t, filepath.Join(dir, opencodeLegacyEntryPointFile), body)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, agnosticMainFile))
	if err != nil {
		t.Fatalf("missing %s: %v", agnosticMainFile, err)
	}
	if string(got) != body {
		t.Errorf("AGNOSTIC_AI.md not byte-identical. got %q", got)
	}
	// A hand-written entry point imports as the shared body alone: slicing
	// it too would sync every section twice.
	if _, err := os.Stat(filepath.Join(dir, "rules", "legacy-rule.md")); !os.IsNotExist(err) {
		t.Errorf("hand-written sections should not also import as rules: %v", err)
	}
}

// With both paths on disk, the root file wins: it is the one OpenCode
// actually walks up for. Reading both would slice the same rules twice.
func TestImportFromOpencode_PrefersRootOverLegacyEntryPoint(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, opencodeEntryPointFile), "# AGENTS.md\n\n## current\n\nnew body.\n")
	writeFile(t, filepath.Join(dir, opencodeLegacyEntryPointFile), "# AGENTS.md\n\n## stale\n\nold body.\n")
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, agnosticMainFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "new body.") || strings.Contains(string(got), "old body.") {
		t.Errorf("the root entry-point should be the one imported, got %q", got)
	}
}

// Commands land in the commands source; native agents and skill folders
// land in theirs. Pre-native projects that only had agents-as-commands
// import those files as command specs, matching what OpenCode runs today.
func TestImportFromOpencode_AgentsSkillsAndCommands(t *testing.T) {
	dir := t.TempDir()
	cmdBody := "---\ndescription: Ship it\n---\n\nDeploy steps.\n"
	writeFile(t, filepath.Join(dir, opencodeCommandsDir, "deploy.md"), cmdBody)
	agentBody := "---\ndescription: Review diffs.\nmode: subagent\n---\n\nReview diffs.\n"
	writeFile(t, filepath.Join(dir, opencodeAgentsDir, "reviewer.md"), agentBody)
	writeFile(t, filepath.Join(dir, opencodeSkillsDir, "greet", "SKILL.md"), "---\nname: greet\n---\nhi\n")
	writeFile(t, filepath.Join(dir, opencodeSkillsDir, "greet", "helper.sh"), "echo hi\n")

	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "commands", "deploy.md"))
	if err != nil {
		t.Fatalf("missing commands/deploy.md: %v", err)
	}
	if string(got) != cmdBody {
		t.Errorf("command not byte-identical. got %q", got)
	}
	got, err = os.ReadFile(filepath.Join(dir, "agents", "reviewer.md"))
	if err != nil {
		t.Fatalf("missing agents/reviewer.md: %v", err)
	}
	if string(got) != agentBody {
		t.Errorf("agent not byte-identical. got %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "greet", "helper.sh")); err != nil {
		t.Errorf("skill folder should import with assets: %v", err)
	}
}

func TestImportFromOpencode_KeepsCommandSubagentFlag(t *testing.T) {
	dir := t.TempDir()
	body := "---\nagent: build\nsubagent: false\n---\n\nProbe.\n"
	writeFile(t, filepath.Join(dir, opencodeCommandsDir, "probe.md"), body)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "commands", "probe.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Errorf("subagent flag not kept. got %q", got)
	}
}

func TestImportFromOpencode_DropsCommandSubagentRemovedNatively(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "commands", "probe.md"), "---\nagent: build\nsubagent: true\n---\n\nProbe.\n")
	native := "---\nagent: build\n---\n\nProbe.\n"
	writeFile(t, filepath.Join(dir, opencodeCommandsDir, "probe.md"), native)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "commands", "probe.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != native {
		t.Errorf("subagent should be gone after native removal. got %q", got)
	}
}

func TestImportFromOpencode_ImportsMCP(t *testing.T) {
	dir := t.TempDir()
	settings := `{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "fs": {
      "type": "local",
      "command": ["fs-server", "--root", "."],
      "environment": {"TOKEN": "abc"}
    }
  }
}`
	writeFile(t, filepath.Join(dir, opencodeMCPFile), settings)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mcps", "fs.yaml"))
	if err != nil {
		t.Fatalf("missing mcps/fs.yaml: %v", err)
	}
	out := string(got)
	for _, want := range []string{
		"name: fs",
		"command: fs-server",
		"args:",
		"- --root",
		"env:",
		"TOKEN: ${TOKEN}",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in mcp file:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"type: local", "environment:", "command:\n  - fs-server"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in mcp file:\n%s", unwanted, out)
		}
	}
}

func TestImportFromOpencode_RemoteMCP(t *testing.T) {
	dir := t.TempDir()
	settings := `{
  "mcp": {
    "remote-fs": {"type": "remote", "url": "https://example.test/mcp"}
  }
}`
	writeFile(t, filepath.Join(dir, opencodeMCPFile), settings)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mcps", "remote-fs.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)
	if !strings.Contains(out, "url: https://example.test/mcp") {
		t.Errorf("expected url in mcp file:\n%s", out)
	}
	// OpenCode's `type: remote` is dropped during normalization, then
	// the shared writer synthesizes `type: http` from the url-bearing
	// entry shape so a subsequent emit knows which transport branch
	// to take. The opencode adapter still re-translates http→remote
	// on emit.
	if !strings.Contains(out, "type: http") {
		t.Errorf("expected synthesized type: http for url-bearing mcp:\n%s", out)
	}
	if strings.Contains(out, "type: remote") {
		t.Errorf("opencode-specific type: remote should be dropped:\n%s", out)
	}
}

// OpenCode's `enabled: false` round-trips to the spec's own `disabled:
// true` field, the inverse of what the opencode adapter emits (#555).
// Without this, re-syncing an imported project would drop the disabled
// state and OpenCode would start running the server.
func TestImportFromOpencode_DisabledMCP(t *testing.T) {
	dir := t.TempDir()
	settings := `{
  "mcp": {
    "fs": {"type": "local", "command": ["fs-server"], "enabled": false}
  }
}`
	writeFile(t, filepath.Join(dir, opencodeMCPFile), settings)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mcps", "fs.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)
	if !strings.Contains(out, "disabled: true") {
		t.Errorf("expected disabled: true in mcp file:\n%s", out)
	}
	if strings.Contains(out, "enabled") {
		t.Errorf("opencode-specific enabled key should not leak into the spec:\n%s", out)
	}
}

// An entry with no `enabled` key (the common case) gets no `disabled`
// key in the recovered spec either.
func TestImportFromOpencode_EnabledMCPHasNoDisabledKey(t *testing.T) {
	dir := t.TempDir()
	settings := `{
  "mcp": {
    "fs": {"type": "local", "command": ["fs-server"]}
  }
}`
	writeFile(t, filepath.Join(dir, opencodeMCPFile), settings)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mcps", "fs.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)
	if strings.Contains(out, "disabled") {
		t.Errorf("expected no disabled key for an enabled server, got:\n%s", out)
	}
}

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
	writeFile(t, filepath.Join(dir, opencodeMCPFile),
		`{"mcp":{"gh":{"type":"remote","url":"https://example.com/mcp","oauth":false,"timeout":5000}}}`)

	execCLI(t, "import", "opencode")
	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"))
	if !strings.Contains(spec, "x-opencode:\n    oauth: false") || !strings.Contains(spec, "\ntimeout: 5000") {
		t.Errorf("oauth must sit under x-opencode and timeout stay portable:\n%s", spec)
	}

	execCLI(t, "sync")
	first := readFile(t, filepath.Join(dir, opencodeMCPFile))
	if !strings.Contains(first, `"oauth": false`) || !strings.Contains(first, `"timeout": 5000`) {
		t.Fatalf("sync must write oauth and timeout back:\n%s", first)
	}
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")
	if got := readFile(t, filepath.Join(dir, opencodeMCPFile)); got != first {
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
	writeFile(t, filepath.Join(dir, opencodeMCPFile),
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
	writeFile(t, filepath.Join(dir, opencodeMCPFile), native)
	execCLI(t, "import", "opencode")
	imported := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"))
	if !strings.Contains(imported, "x-opencode:") || !strings.Contains(imported, "{env:GH_SECRET}") {
		t.Errorf("native reference lost from spec:\n%s", imported)
	}
	if err := os.Remove(filepath.Join(dir, opencodeMCPFile)); err != nil {
		t.Fatal(err)
	}
	execCLI(t, "sync")
	first := readFile(t, filepath.Join(dir, opencodeMCPFile))
	if !strings.Contains(first, `"clientSecret": "{env:GH_SECRET}"`) {
		t.Errorf("sync must restore the native reference:\n%s", first)
	}
	execCLI(t, "import", "opencode")
	execCLI(t, "sync")
	if got := readFile(t, filepath.Join(dir, opencodeMCPFile)); got != first {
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
			writeFile(t, filepath.Join(dir, opencodeMCPFile), `{"mcp":{"gh":{"type":"remote","url":"https://example.com/mcp","oauth":{"clientSecret":"`+value+`"}}}}`)
			execCLI(t, "import", "opencode")
			if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml")); !os.IsNotExist(err) {
				t.Errorf("unsafe reference imported: %v", err)
			}
		})
	}
}

func TestImportFromOpencode_PreservesAbsentAgentMode(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, opencodeAgentsDir, "reviewer.md"), "Review changes.\n")
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got := agentFrontmatter(t, filepath.Join(dir, "agents", "reviewer.md"))
	custom, _ := got["x-opencode"].(map[string]any)
	if mode, ok := custom["mode"]; !ok || mode != nil {
		t.Errorf("want a native mode deletion marker, got %#v", got)
	}
}

func TestImportFromOpencode_RecognizesNativeFrontmatterAfterBlankLines(t *testing.T) {
	dir := t.TempDir()
	body := "\U0000FEFF\r\n---\r\ndescription: Reviewer\r\nmode: primary\r\n---\r\nReview.\r\n"
	writeFile(t, filepath.Join(dir, opencodeAgentsDir, "reviewer.md"), body)
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got := agentFrontmatter(t, filepath.Join(dir, "agents", "reviewer.md"))
	if got["mode"] != "primary" || got["description"] != "Reviewer" {
		t.Errorf("lost native frontmatter: %#v", got)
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
