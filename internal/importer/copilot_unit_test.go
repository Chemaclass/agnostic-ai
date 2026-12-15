package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
)

func TestImportFromCopilot_NoSources(t *testing.T) {
	dir := t.TempDir()
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, AgnosticMainFile)); !os.IsNotExist(err) {
		t.Errorf("expected no AGNOSTIC_AI.md when copilot-instructions absent: %v", err)
	}
}

func TestImportFromCopilot_MirrorsMainFile(t *testing.T) {
	dir := t.TempDir()
	body := "# Copilot\n\n## rule-a\n\nbody.\n"
	writeFile(t, filepath.Join(dir, copilotMainFile), body)
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, AgnosticMainFile))
	if err != nil {
		t.Fatalf("missing %s: %v", AgnosticMainFile, err)
	}
	if string(got) != body {
		t.Errorf("AGNOSTIC_AI.md not byte-identical. got %q", got)
	}
}

func TestImportFromCopilot_PrefersInstructionsDir(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, copilotMainFile), "## sliced\n\nfrom main.\n")
	writeFile(t, filepath.Join(dir, copilotInstructionsDir, "go-style.instructions.md"),
		"---\napplyTo: \"**/*.go\"\n---\n\ngofmt clean.\n")

	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "rules", "go-style.md"))
	if err != nil {
		t.Fatalf("missing rules/go-style.md: %v", err)
	}
	out := string(got)
	for _, want := range []string{"name: go-style", "globs: '**/*.go'", "gofmt clean."} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "rules", "sliced.md")); !os.IsNotExist(err) {
		t.Errorf("main file should not be sliced when instructions dir exists: %v", err)
	}
}

func TestImportFromCopilot_DropsCatchAllApplyTo(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, copilotInstructionsDir, "rule-a.instructions.md"),
		"---\napplyTo: \"**\"\n---\n\nbody.\n")
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "rules", "rule-a.md"))
	if strings.Contains(string(got), "globs:") {
		t.Errorf("catch-all ** should not become globs:\n%s", got)
	}
	if strings.Contains(string(got), "applyTo") {
		t.Errorf("applyTo should be translated, got:\n%s", got)
	}
}

func TestImportFromCopilot_ChatmodesBecomeAgents(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, copilotChatmodesDir, "reviewer.chatmode.md"),
		"---\ndescription: Review diffs\nmodel: gpt-4\n---\n\nReview diffs.\n")
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "agents", "reviewer.md"))
	if err != nil {
		t.Fatalf("missing agents/reviewer.md: %v", err)
	}
	for _, want := range []string{"name: reviewer", "description: Review diffs", "Review diffs."} {
		if !strings.Contains(string(got), want) {
			t.Errorf("expected %q in agent file:\n%s", want, got)
		}
	}
}

// Older syncs flattened agents and skills into prefixed instruction files
// under our header; only such a file routes by its prefix.
func TestImportFromCopilot_AgentAndSkillPrefixesRoute(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, copilotInstructionsDir, "agent-reviewer.instructions.md"),
		"---\napplyTo: \"**\"\n---\n\n"+header.Line(header.FormatMarkdown)+"\nReview diffs.\n")
	writeFile(t, filepath.Join(dir, copilotInstructionsDir, "skill-yaml-validator.instructions.md"),
		"---\napplyTo: \"**\"\n---\n\n"+header.Line(header.FormatMarkdown)+"\nValidate yaml.\n")
	writeFile(t, filepath.Join(dir, copilotInstructionsDir, "go-style.instructions.md"),
		"---\napplyTo: \"**/*.go\"\n---\n\ngofmt clean.\n")

	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "reviewer.md")); err != nil {
		t.Errorf("agent-* should land in agents/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "yaml-validator.md")); err != nil {
		t.Errorf("skill-* should land in skills/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rules", "go-style.md")); err != nil {
		t.Errorf("plain instruction should land in rules/: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rules", "agent-reviewer.md")); !os.IsNotExist(err) {
		t.Errorf("agent-* should NOT land in rules/: %v", err)
	}
}

func TestImportFromCopilot_ItalicDescriptionMovesToFrontmatter(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, copilotInstructionsDir, "rule-a.instructions.md"),
		"---\napplyTo: \"**\"\n---\n\n_The reason in italics_\n\nBody text.\n")
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "rules", "rule-a.md"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)
	if !strings.Contains(out, "description: The reason in italics") {
		t.Errorf("expected description lifted into frontmatter:\n%s", out)
	}
	if strings.Contains(out, "_The reason in italics_") {
		t.Errorf("italic line should be stripped from body:\n%s", out)
	}
}

func TestImportFromCopilot_ImportsMCP(t *testing.T) {
	dir := t.TempDir()
	settings := `{
  "servers": {
    "fs": {"command": "fs-server"}
  }
}`
	writeFile(t, filepath.Join(dir, CopilotMCPFile), settings)
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "mcps", "fs.yaml"))
	if err != nil {
		t.Fatalf("missing mcps/fs.yaml: %v", err)
	}
	if !strings.Contains(string(got), "command: fs-server") {
		t.Errorf("expected command in mcp: %s", got)
	}
}

func TestImportFromCopilot_ImportsCLIMCPWithVSCodePrecedence(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, CopilotMCPFile), `{"servers":{"shared":{"command":"vscode-server"}}}`)
	writeFile(t, filepath.Join(dir, copilotCLIMCPFile), `{"mcpServers":{
		"shared":{"command":"cli-shared"},
		"cli-only":{"command":"cli-only-server"}
	}}`)
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "mcps", "shared.yaml")); !strings.Contains(got, "command: vscode-server") {
		t.Errorf("the VS Code server should win a duplicate name: %s", got)
	}
	if got := readFile(t, filepath.Join(dir, "mcps", "cli-only.yaml")); !strings.Contains(got, "command: cli-only-server") {
		t.Errorf("the CLI-only server was not imported: %s", got)
	}
}

func TestImportFromCopilot_ReadsEachFilesReferenceForm(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, CopilotMCPFile), `{"servers":{"editor":{"command":"e","env":{"TOKEN":"${env:TOKEN}"},"args":["${env:ROOT}"],"type":"stdio"}}}`)
	writeFile(t, filepath.Join(dir, copilotCLIMCPFile), `{"mcpServers":{
		"cli":{"command":"c","env":{"TOKEN":"${CLI_TOKEN}","MODE":"${MODE:-dev}"}},
		"remote":{"type":"http","url":"https://x/mcp","headers":{"Authorization":"Bearer ${API_KEY}"}}
	}}`)
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	editor := readFile(t, filepath.Join(dir, "mcps", "editor.yaml"))
	for _, want := range []string{"TOKEN: ${TOKEN}", "${ROOT}"} {
		if !strings.Contains(editor, want) {
			t.Errorf("editor server missing %q:\n%s", want, editor)
		}
	}
	cli := readFile(t, filepath.Join(dir, "mcps", "cli.yaml"))
	for _, want := range []string{"TOKEN: ${CLI_TOKEN}", "MODE:"} {
		if !strings.Contains(cli, want) {
			t.Errorf("cli server missing %q:\n%s", want, cli)
		}
	}
	if remote := readFile(t, filepath.Join(dir, "mcps", "remote.yaml")); !strings.Contains(remote, "Bearer ${API_KEY}") {
		t.Errorf("remote server:\n%s", remote)
	}
}

func TestImportFromCopilot_RefusesNamesThatCollideAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, CopilotMCPFile), `{"servers":{"foo":{"command":"e","type":"stdio"}}}`)
	writeFile(t, filepath.Join(dir, copilotCLIMCPFile), `{"mcpServers":{"Foo":{"command":"c"},"aaa":{"command":"a"}}}`)
	if err := importFromCopilot(dir, rootSources()); err == nil {
		t.Fatal("want an error for Foo and foo, which share a file name on a case-insensitive disk")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "mcps"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) > 0 {
		t.Errorf("want no MCP spec written, got %d", len(entries))
	}
}

func TestImportFromCopilot_ImportsProjectModel(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{
  "model": "gpt-5.4",
  "respectGitignore": true
}`)
	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, filepath.Join(dir, "settings", "copilot.yaml"))
	if !strings.Contains(got, "copilot: gpt-5.4") {
		t.Errorf("project model not imported:\n%s", got)
	}
}

// Native agent profiles and skill folders round-trip into the agents
// and skills sources; the .agent infix drops from the filename.
func TestImportFromCopilot_NativeAgentsAndSkills(t *testing.T) {
	dir := t.TempDir()
	agentBody := "---\nname: reviewer\ndescription: Review diffs.\n---\nReview diffs.\n"
	writeFile(t, filepath.Join(dir, copilotAgentsDir, "reviewer.agent.md"), agentBody)
	writeFile(t, filepath.Join(dir, copilotSkillsDirs[0], "greet", "SKILL.md"), "---\nname: greet\n---\nhi\n")
	writeFile(t, filepath.Join(dir, copilotSkillsDirs[0], "greet", "helper.sh"), "echo hi\n")

	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "agents", "reviewer.md"))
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

// The vendor documents three project skill directories, not one. A repo
// on the shared `.agents/skills` layout used to import zero skills (#854).
func TestImportFromCopilot_ImportsEveryProjectSkillPathWithPrecedence(t *testing.T) {
	dir := t.TempDir()
	for _, path := range copilotSkillsDirs {
		name := strings.TrimPrefix(filepath.Dir(path), ".")
		writeFile(t, filepath.Join(dir, path, name, "SKILL.md"),
			"---\nname: "+name+"\n---\n\n"+name+" body\n")
		writeFile(t, filepath.Join(dir, path, "shared", "SKILL.md"),
			"---\nname: shared\n---\n\nfrom "+name+"\n")
	}

	if err := importFromCopilot(dir, rootSources()); err != nil {
		t.Fatal(err)
	}

	for _, path := range copilotSkillsDirs {
		name := strings.TrimPrefix(filepath.Dir(path), ".")
		got := readFile(t, filepath.Join(dir, "skills", name, "SKILL.md"))
		if !strings.Contains(got, name+" body") {
			t.Errorf("%s skill not imported:\n%s", path, got)
		}
	}
	shared := readFile(t, filepath.Join(dir, "skills", "shared", "SKILL.md"))
	if !strings.Contains(shared, "from github") {
		t.Errorf(".github/skills should win a same-name collision:\n%s", shared)
	}
}

// A profile's name is VS Code's display name; the spec keeps the file's
// name so sync writes the agent back to the same file.
func TestCopilotAgentIdentity_MovesADisplayNameAside(t *testing.T) {
	got := copilotAgentIdentity("---\nname: Data\ndescription: Queries.\n---\n\nBody.\n", "data")
	for _, want := range []string{"name: data\n", "x-copilot:\n  name: \"Data\"", "Body."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if same := "---\nname: data\n---\n\nBody.\n"; copilotAgentIdentity(same, "data") != same {
		t.Error("a name equal to the file name should stay as written")
	}
}

func TestImportCopilotHooks_ReadsTimeoutAliasAndPrefersBash(t *testing.T) {
	alias := NormalizeCopilotHook("sessionStart", map[string]any{"type": "command", "command": "run.sh", "timeout": 90})
	if alias["timeout"] != 90 {
		t.Errorf("timeout alias = %#v", alias["timeout"])
	}
	both := NormalizeCopilotHook("sessionStart", map[string]any{"type": "command", "command": "fallback.sh", "bash": "linux.sh", "timeoutSec": 5, "timeout": 90})
	if both["command"] != "linux.sh" {
		t.Errorf("command = %#v, want the bash entry", both["command"])
	}
	if both["commandWindows"] != "fallback.sh" {
		t.Errorf("commandWindows = %#v, want the command fallback kept", both["commandWindows"])
	}
	if both["timeout"] != 5 {
		t.Errorf("timeout = %#v, want timeoutSec to win", both["timeout"])
	}
}
