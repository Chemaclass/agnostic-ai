package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportFromOpencode_NoSources(t *testing.T) {
	dir := t.TempDir()
	if err := importFromOpencode(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, AgnosticMainFile)); !os.IsNotExist(err) {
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
	got, err := os.ReadFile(filepath.Join(dir, AgnosticMainFile))
	if err != nil {
		t.Fatalf("missing %s: %v", AgnosticMainFile, err)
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
	got, err := os.ReadFile(filepath.Join(dir, AgnosticMainFile))
	if err != nil {
		t.Fatalf("missing %s: %v", AgnosticMainFile, err)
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
	got, err := os.ReadFile(filepath.Join(dir, AgnosticMainFile))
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
	writeFile(t, filepath.Join(dir, OpencodeMCPFile), settings)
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
	writeFile(t, filepath.Join(dir, OpencodeMCPFile), settings)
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
	writeFile(t, filepath.Join(dir, OpencodeMCPFile), settings)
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
	writeFile(t, filepath.Join(dir, OpencodeMCPFile), settings)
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
