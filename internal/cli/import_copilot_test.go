package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportCopilotHooks_RoundTripsHandlerForms(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	const native = `{"version":1,"hooks":{"sessionStart":[
{"type":"prompt","prompt":"Read project notes."},
{"type":"http","url":"https://example.test/check","headers":{"Authorization":"Bearer $TOKEN"},"allowedEnvVars":["TOKEN"],"timeoutSec":20}
],"PreToolUse":[{"type":"command","matcher":"Bash","exec":"./scripts/check","args":["--strict"],"timeoutSec":10}]}}`
	writeFile(t, filepath.Join(copilotHooksDir, "custom.json"), native)
	execCLI(t, "import", "copilot")
	execCLI(t, "sync", "-t", "copilot")

	data := readFile(t, filepath.Join(copilotHooksDir, "agnostic-ai.json"))
	var got struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Hooks["sessionStart"]) != 2 || len(got.Hooks["PreToolUse"]) != 1 {
		t.Fatalf("round-trip handlers = %#v", got.Hooks)
	}
	byType := map[string]map[string]any{}
	for _, handler := range got.Hooks["sessionStart"] {
		kind, _ := handler["type"].(string)
		byType[kind] = handler
	}
	prompt, http := byType["prompt"], byType["http"]
	if prompt["type"] != "prompt" || prompt["prompt"] != "Read project notes." {
		t.Errorf("prompt = %#v", prompt)
	}
	if http["type"] != "http" || http["url"] != "https://example.test/check" || http["timeoutSec"] != float64(20) {
		t.Errorf("http = %#v", http)
	}
	command := got.Hooks["PreToolUse"][0]
	if command["exec"] != "./scripts/check" || command["timeoutSec"] != float64(10) {
		t.Errorf("command = %#v", command)
	}
}

func TestImportFromCopilot_NoSources(t *testing.T) {
	dir := t.TempDir()
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, agnosticMainFile)); !os.IsNotExist(err) {
		t.Errorf("expected no AGNOSTIC_AI.md when copilot-instructions absent: %v", err)
	}
}

func TestImportFromCopilot_MirrorsMainFile(t *testing.T) {
	dir := t.TempDir()
	body := "# Copilot\n\n## rule-a\n\nbody.\n"
	writeFile(t, filepath.Join(dir, copilotMainFile), body)
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, agnosticMainFile))
	if err != nil {
		t.Fatalf("missing %s: %v", agnosticMainFile, err)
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

	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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

	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	writeFile(t, filepath.Join(dir, copilotMCPFile), settings)
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	writeFile(t, filepath.Join(dir, copilotMCPFile), `{"servers":{"shared":{"command":"vscode-server"}}}`)
	writeFile(t, filepath.Join(dir, copilotCLIMCPFile), `{"mcpServers":{
		"shared":{"command":"cli-shared"},
		"cli-only":{"command":"cli-only-server"}
	}}`)
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	writeFile(t, filepath.Join(dir, copilotMCPFile), `{"servers":{"editor":{"command":"e","env":{"TOKEN":"${env:TOKEN}"},"args":["${env:ROOT}"],"type":"stdio"}}}`)
	writeFile(t, filepath.Join(dir, copilotCLIMCPFile), `{"mcpServers":{
		"cli":{"command":"c","env":{"TOKEN":"${CLI_TOKEN}","MODE":"${MODE:-dev}"}},
		"remote":{"type":"http","url":"https://x/mcp","headers":{"Authorization":"Bearer ${API_KEY}"}}
	}}`)
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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
	writeFile(t, filepath.Join(dir, copilotMCPFile), `{"servers":{"foo":{"command":"e","type":"stdio"}}}`)
	writeFile(t, filepath.Join(dir, copilotCLIMCPFile), `{"mcpServers":{"Foo":{"command":"c"},"aaa":{"command":"a"}}}`)
	if err := importFromCopilot(dir, rootSources(), nil); err == nil {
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

func TestPacksApply_AdoptsCopilotCLIAndKeepsUnrelatedServer(t *testing.T) {
	makePackApplyFixture(t, false)
	const original = `{"mcpServers":{"other":{"command":"fixture-other","args":["show"],"tools":["lookup"],"timeout":4500}}}`
	writeFile(t, copilotCLIMCPFile, original)
	runPackApplyFixture(t, packApplyFixtureSource, "--targets", "copilot")
	before := snapshotFiles(t, copilotCLIMCPFile, appliedPackPath(packApplyFixtureName))

	out, err := runCLI(t, "use", "copilot")
	if err != nil {
		t.Fatalf("adopt existing project: %v\n%s", err, out)
	}
	wantPackAdoptionSteps(t, out)
	assertPackAdoptionFiles(t, before)
	if got := readFile(t, filepath.Join(defaultBaseDir, "mcps", "other.yaml")); !strings.Contains(got, "fixture-other") {
		t.Errorf("adoption did not import the unrelated server: %s", got)
	}
	mustNotExist(t, filepath.Join(defaultBaseDir, "mcps", packApplyFixtureMCP+".yaml"))

	runPackApplyFixture(t, packApplyFixtureName, "--remove")
	if got := readFile(t, copilotCLIMCPFile); got != original {
		t.Errorf("removing the applied pack changed the unrelated server: %s", got)
	}
	execCLI(t, "packs", "add", packApplyFixtureSource)
	execCLI(t, "sync")
	wantPackApplyLaunch(t, copilotCLIMCPFile, "mcpServers", "other", "fixture-other", "show")
	wantPackApplyLaunch(t, copilotCLIMCPFile, "mcpServers", packApplyFixtureMCP, "fixture-program", "show")
	value, present, err := readPackApplyMCP([]byte(readFile(t, copilotCLIMCPFile)), packApplyMCP{path: copilotCLIMCPFile, container: "mcpServers", name: "other"})
	if err != nil || !present {
		t.Fatalf("read synced Copilot CLI server: present %t, %v", present, err)
	}
	var got struct {
		Tools   []string `json:"tools"`
		Timeout int      `json:"timeout"`
	}
	if err := json.Unmarshal(value, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Tools, []string{"lookup"}) || got.Timeout != 4500 {
		t.Errorf("server fields = %+v, want the imported tools and timeout", got)
	}
}

func TestImportFromCopilot_ImportsProjectModel(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{
  "model": "gpt-5.4",
  "respectGitignore": true
}`)
	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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

	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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

	if err := importFromCopilot(dir, rootSources(), nil); err != nil {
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

func TestImportCopilotHooks_RestoresRepositoryRelativeScriptPath(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	writeFile(t, filepath.Join(copilotHooksDir, "custom.json"), `{"version":1,"hooks":{"PreToolUse":[
{"type":"command","command":"../.agnostic-ai/hooks/guard.sh","cwd":"sub"},
{"type":"command","exec":"node","args":["../.github/hooks/scripts/guard.js","--strict"],"cwd":"sub"},
{"type":"command","exec":"./.github/hooks/scripts/guard","cwd":"sub"},
{"type":"command","exec":"./scripts/user","cwd":"sub"},
{"type":"command","exec":"C:/Tools/guard.exe","cwd":"sub"},
{"type":"command","command":"C:/Tools/other.exe","cwd":"sub"}
]}}`)
	execCLI(t, "import", "copilot")
	execCLI(t, "sync", "-t", "copilot")
	data := readFile(t, filepath.Join(copilotHooksDir, "agnostic-ai.json"))
	for _, want := range []string{`"command": "../.agnostic-ai/hooks/guard.sh"`, `"../.github/hooks/scripts/guard.js"`, `"command": "./scripts/user"`, `"command": "C:/Tools/guard.exe"`, `"command": "C:/Tools/other.exe"`, `"command": "../.github/hooks/scripts/guard"`} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %s in:\n%s", want, data)
		}
	}
	specs, _ := filepath.Glob(filepath.Join(".agnostic-ai", "hooks", "*.yaml"))
	var all string
	var allSb315 strings.Builder
	for _, f := range specs {
		allSb315.WriteString(readFile(t, f))
	}
	all += allSb315.String()
	if !strings.Contains(all, "command: .agnostic-ai/hooks/guard.sh") || !strings.Contains(all, ".github/hooks/scripts/guard.js") || strings.Contains(all, "../") {
		t.Errorf("imported specs keep native-relative paths:\n%s", all)
	}
}

func TestImportCopilotHooks_RoundTripsBashAndPowershell(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	writeFile(t, filepath.Join(copilotHooksDir, "custom.json"), `{"version":1,"hooks":{"sessionStart":[{"type":"command","bash":"./start.sh","powershell":"./start.ps1"}]}}`)
	execCLI(t, "import", "copilot")
	execCLI(t, "sync", "-t", "copilot")

	var got struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(copilotHooksDir, "agnostic-ai.json"))), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Hooks["sessionStart"]) != 1 {
		t.Fatalf("handlers = %#v", got.Hooks)
	}
	if h := got.Hooks["sessionStart"][0]; h["bash"] != "./start.sh" || h["powershell"] != "./start.ps1" {
		t.Errorf("handler = %#v", h)
	}
}

// The vendor's per-server sandbox example survives import then sync,
// beside the top-level sandbox the file already kept (#2212).
func TestImportCopilotMCP_RoundTripsPerServerSandbox(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	writeFile(t, copilotMCPFile, `{
  "sandbox": {"filesystem": {"denyRead": ["~/.ssh"]}},
  "servers": {
    "box": {
      "type": "stdio",
      "command": "node",
      "args": ["server.js"],
      "sandboxEnabled": true,
      "sandbox": {
        "filesystem": {"allowWrite": ["${workspaceFolder}"]},
        "network": {"allowedDomains": ["api.example.com"]}
      }
    }
  }
}`)
	execCLI(t, "import", "copilot")
	execCLI(t, "sync", "-t", "copilot")

	var got struct {
		Sandbox map[string]any            `json:"sandbox"`
		Servers map[string]map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, copilotMCPFile)), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"filesystem": map[string]any{"allowWrite": []any{"${workspaceFolder}"}},
		"network":    map[string]any{"allowedDomains": []any{"api.example.com"}},
	}
	if box := got.Servers["box"]["sandbox"]; !reflect.DeepEqual(box, want) {
		t.Errorf("box sandbox = %#v, want %#v", box, want)
	}
	if got.Sandbox["filesystem"] == nil {
		t.Errorf("top-level sandbox lost: %#v", got.Sandbox)
	}
}

func TestImportCopilot_RoundTripsRepositoryPluginDefaults(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	settingsPath := filepath.Join(dir, ".github", "copilot", "settings.json")
	const native = `{"respectGitignore": true, "enabledPlugins": {"team@mkt": true, "old@mkt": false}, "extraKnownMarketplaces": {"mkt": {"source": {"source": "github", "repo": "o/r"}, "autoUpdate": true}}}`
	writeFile(t, settingsPath, native)

	execCLI(t, "import", "copilot")

	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml"))
	for _, want := range []string{"x-copilot:", "enabledPlugins:", "team@mkt: true", "extraKnownMarketplaces:", "repo: o/r", "autoUpdate: true"} {
		if !strings.Contains(spec, want) {
			t.Errorf("settings/copilot.yaml must carry %q:\n%s", want, spec)
		}
	}
	if strings.Contains(spec, "respectGitignore") {
		t.Errorf("only the plugin keys move into the spec:\n%s", spec)
	}

	execCLI(t, "sync")
	var want, got map[string]any
	if err := json.Unmarshal([]byte(native), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFile(t, settingsPath)), &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"enabledPlugins", "extraKnownMarketplaces", "respectGitignore"} {
		if !reflect.DeepEqual(got[key], want[key]) {
			t.Errorf("%s changed across import and sync: got %#v, want %#v", key, got[key], want[key])
		}
	}
	execCLI(t, "sync", "--check")

	execCLI(t, "import", "copilot")
	if again := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml")); again != spec {
		t.Errorf("a second import changed the spec:\n%s\nwant:\n%s", again, spec)
	}
}

func TestImportCopilot_KeepsPluginDefaultsBesideAnOverriddenEffort(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "effort: low\n")
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{"effortLevel": "high", "enabledPlugins": {"team@mkt": true}}`)

	execCLI(t, "import", "copilot")

	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml"))
	if strings.Count(spec, "x-copilot:") != 1 || !strings.Contains(spec, "effortLevel: high") || !strings.Contains(spec, "team@mkt: true") {
		t.Errorf("x-copilot must hold both the effort and the plugin defaults:\n%s", spec)
	}
}

func TestImportCopilot_KeepsHandWrittenHatchKeysOnReimport(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	specPath := filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml")
	writeFile(t, specPath, "x-copilot:\n  deniedUrls: [evil.example]\n  respectGitignore: true\n  effortLevel: ultra\n")
	execCLI(t, "sync")
	settingsPath := filepath.Join(dir, ".github", "copilot", "settings.json")
	var native map[string]any
	if err := json.Unmarshal([]byte(readFile(t, settingsPath)), &native); err != nil {
		t.Fatal(err)
	}
	native["enabledPlugins"] = map[string]any{"team@mkt": true}
	edited, err := json.Marshal(native)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, settingsPath, string(edited))

	execCLI(t, "import", "copilot")

	spec := readFile(t, specPath)
	for _, want := range []string{"evil.example", "respectGitignore: true", "effortLevel: ultra", "team@mkt: true"} {
		if !strings.Contains(spec, want) {
			t.Errorf("re-import must keep %q in x-copilot:\n%s", want, spec)
		}
	}
}

func TestImportCopilot_LeavesPluginKeysAnotherSpecSets(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "x-copilot:\n  enabledPlugins:\n    team@mkt: true\n")
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{"model": "gpt-6-sol", "enabledPlugins": {"team@mkt": true}}`)

	execCLI(t, "import", "copilot")

	if spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml")); strings.Contains(spec, "enabledPlugins") {
		t.Errorf("a key team.yaml sets must not be copied into copilot.yaml:\n%s", spec)
	}
}

func TestImportCopilot_ImportsPluginKeysAnotherSpecLeavesNull(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "x-copilot:\n  enabledPlugins:\n")
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{"enabledPlugins": {"team@mkt": true}}`)

	execCLI(t, "import", "copilot")

	if spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml")); !strings.Contains(spec, "team@mkt: true") {
		t.Errorf("sync skips a null hatch value, so import must still carry the native plugins:\n%s", spec)
	}
}

func TestImportCopilot_ImportsPluginKeysASpecForAnotherToolSets(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "targets: [claude]\nx-copilot:\n  enabledPlugins:\n    other@mkt: true\n")
	writeFile(t, filepath.Join(dir, ".github", "copilot", "settings.json"), `{"enabledPlugins": {"team@mkt": true}}`)

	execCLI(t, "import", "copilot")

	if spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "copilot.yaml")); !strings.Contains(spec, "team@mkt: true") {
		t.Errorf("sync never sends team.yaml to copilot, so import must carry the native plugins:\n%s", spec)
	}
}

func TestImportCopilot_AgentKeepsToolsInvocationFlagsAndHooks(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	const native = "---\nname: quiet\ndescription: No tools\ntools: []\nuser-invocable: false\ndisable-model-invocation: true\nhooks:\n  preToolUse:\n    - type: command\n      bash: echo hi\n---\nBody\n"
	writeFile(t, filepath.Join(copilotAgentsDir, "quiet.agent.md"), native)
	execCLI(t, "import", "copilot")
	execCLI(t, "sync", "-t", "copilot")

	got := readFile(t, filepath.Join(copilotAgentsDir, "quiet.agent.md"))
	for _, want := range []string{"tools: []", "user-invocable: false", "disable-model-invocation: true", "hooks:", "bash: echo hi"} {
		if !strings.Contains(got, want) {
			t.Errorf("agent lost %q:\n%s", want, got)
		}
	}
}

func TestImportCopilotHooks_ReadsTimeoutAliasAndPrefersBash(t *testing.T) {
	alias := normalizeCopilotHook("sessionStart", map[string]any{"type": "command", "command": "run.sh", "timeout": 90})
	if alias["timeout"] != 90 {
		t.Errorf("timeout alias = %#v", alias["timeout"])
	}
	both := normalizeCopilotHook("sessionStart", map[string]any{"type": "command", "command": "fallback.sh", "bash": "linux.sh", "timeoutSec": 5, "timeout": 90})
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

func TestImportCopilot_AgentReimportDropsDeletedNativeKeys(t *testing.T) {
	const native = "---\nname: quiet\ndescription: d\nuser-invocable: false\ndisable-model-invocation: true\nhooks:\n  preToolUse:\n    - type: command\n      bash: echo hi\n---\nBody\n"
	const path = ".github/agents/quiet.agent.md"
	for name, kept := range map[string]string{
		"one key removed": "---\nname: quiet\ndescription: d\ndisable-model-invocation: true\nhooks:\n  preToolUse:\n    - type: command\n      bash: echo hi\n---\nBody\n",
		"all removed":     "---\nname: quiet\ndescription: d\n---\nBody\n",
	} {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
			writeFile(t, path, native)
			execCLI(t, "import", "copilot")
			execCLI(t, "sync", "-t", "copilot")
			writeFile(t, path, kept)
			execCLI(t, "import", "copilot")
			execCLI(t, "sync", "-t", "copilot")
			got := readFile(t, path)
			for _, key := range []string{"user-invocable", "disable-model-invocation", "hooks:"} {
				if strings.Contains(got, key) != strings.Contains(kept, key) {
					t.Errorf("%s: key %q mismatch after re-import:\n%s", name, key, got)
				}
			}
		})
	}
}

func TestImportCopilot_AgentToolsCommaStringKeepsTools(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	writeFile(t, ".github/agents/s.agent.md", "---\nname: s\ndescription: d\ntools: read, search\n---\nBody\n")
	execCLI(t, "import", "copilot")
	execCLI(t, "sync", "-t", "copilot")
	got := readFile(t, ".github/agents/s.agent.md")
	if !strings.Contains(got, "tools:") || !strings.Contains(got, "read") || !strings.Contains(got, "search") {
		t.Errorf("tools dropped:\n%s", got)
	}
}

func TestImportCopilot_PreservesSharedSkillBeforeClaudeSkill(t *testing.T) {
	dir := importEffortProject(t, "copilot")
	writeFile(t, filepath.Join(dir, ".agents/skills/priority/SKILL.md"), "---\nname: priority\ndescription: Shared winner\n---\nShared winner body.\n")
	writeFile(t, filepath.Join(dir, ".claude/skills/priority/SKILL.md"), "---\nname: priority\ndescription: Claude loser\n---\nClaude loser body.\n")
	execCLI(t, "import", "copilot")
	imported := readFile(t, filepath.Join(dir, ".agnostic-ai/skills/priority/SKILL.md"))
	if !strings.Contains(imported, "Shared winner body.") {
		t.Errorf("import lost the higher-priority shared skill: %s", imported)
	}
	execCLI(t, "sync")
	native := readFile(t, filepath.Join(dir, ".agents/skills/priority/SKILL.md"))
	if !strings.Contains(native, "Shared winner body.") {
		t.Errorf("sync replaced the higher-priority shared skill: %s", native)
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
}

func TestImportCopilot_ChangingSkillGrantsKeepsOtherTargetsPolicy(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	const src = ".agnostic-ai/skills/probe/SKILL.md"
	const dst = ".github/skills/probe/SKILL.md"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot, claude]\n")
	writeFile(t, src, "---\nname: probe\ndescription: Probe files.\nallowed-tools: [read, shell(git diff *)]\n---\n\nRead files.\n")
	execCLI(t, "sync")
	execCLI(t, "import", "copilot")
	if got := readFile(t, src); strings.Contains(got, "x-copilot") || !strings.Contains(got, "shell(git diff *)") {
		t.Errorf("import pinned or replaced the portable list: %s", got)
	}
	writeFile(t, dst, "---\nname: probe\ndescription: Probe files.\n---\n\nRead files.\n")
	execCLI(t, "import", "copilot", "--overwrite")
	execCLI(t, "sync")
	if got := readFile(t, dst); strings.Contains(got, "allowed-tools") {
		t.Errorf("sync restored deleted native approval: %s", got)
	}
	if got := readFile(t, ".claude/skills/probe/SKILL.md"); !strings.Contains(got, "Bash(git diff *)") || !strings.Contains(got, "Read") {
		t.Errorf("Copilot import changed Claude approvals: %s", got)
	}
}

func TestImportCopilot_SharedSkillsDoNotSuppressPortableGrants(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	const src = ".agnostic-ai/skills/probe/SKILL.md"
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot, codex]\noutputs:\n  copilot:\n    skills-dir: '"+filepath.ToSlash(filepath.Join(root, ".agents/skills"))+"'\n")
	writeFile(t, src, "---\nname: probe\ndescription: Probe files.\nallowed-tools: [read]\n---\n\nRead files.\n")
	execCLI(t, "sync")
	if got := readFile(t, ".agents/skills/probe/SKILL.md"); strings.Contains(got, "allowed-tools") {
		t.Errorf("shared skill contains a Copilot approval: %s", got)
	}
	execCLI(t, "import", "copilot")
	if got := readFile(t, src); strings.Contains(got, "x-copilot") || !strings.Contains(got, "allowed-tools: [read]") {
		t.Errorf("import treated a shared omission as a deleted approval: %s", got)
	}
}

func TestImportCopilot_KeepsNativeGrantsInAnotherWritersFolder(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, copilot]\n")
	const src = ".claude/skills/review/SKILL.md"
	writeFile(t, src, "---\nname: review\ndescription: Review.\nallowed-tools: [Read, Bash(git diff *)]\n---\n\nReview.\n")
	execCLI(t, "import", "copilot")
	execCLI(t, "sync")
	for _, dir := range []string{".claude", ".github"} {
		got := readFile(t, filepath.Join(dir, "skills/review/SKILL.md"))
		if !strings.Contains(got, "Read") || !strings.Contains(got, "Bash(git diff *)") || strings.Contains(got, "- bash\n") {
			t.Errorf("%s changed hand-written approvals: %s", dir, got)
		}
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")

	// Only the grant belongs to this import. Keep unrelated owner settings.
	const specPath = ".agnostic-ai/skills/review/SKILL.md"
	body := readFile(t, specPath)
	writeFile(t, specPath, strings.Replace(body, "x-claude:", "x-claude:\n  context: fork", 1))
	// Remove the higher-priority copy so this import reads Claude's file again.
	if err := os.Remove(".github/skills/review/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, src, "---\nname: review\ndescription: Review.\nallowed-tools: Grep\n---\n\nReview.\n")
	execCLI(t, "import", "copilot", "--overwrite")
	if got := readFile(t, specPath); !strings.Contains(got, "context: fork") {
		t.Errorf("updating an approval removed Claude's other fields: %s", got)
	}
	writeFile(t, src, "---\nname: review\ndescription: Review.\n---\n\nReview.\n")
	execCLI(t, "import", "copilot", "--overwrite")
	execCLI(t, "sync")
	if got := readFile(t, src); strings.Contains(got, "allowed-tools") {
		t.Errorf("sync restored a deleted approval: %s", got)
	}
}

func TestImportCopilot_AbsoluteSkillFolderMatchesPreview(t *testing.T) {
	root := testutil.TempCwd(t)
	silence(t)
	custom := filepath.Join(root, "team", "skills")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\noutputs:\n  copilot:\n    skills-dir: '"+filepath.ToSlash(custom)+"'\n")
	writeFile(t, filepath.Join(custom, "review/SKILL.md"), "---\nname: review\ndescription: Review.\nallowed-tools: view\n---\n\nReview.\n")
	out := captureStdout(t, func() { execCLI(t, "import", "copilot", "--dry-run", "--diff") })
	if !strings.Contains(out, "allowed-tools: view") {
		t.Errorf("preview missed native grant: %s", out)
	}
	execCLI(t, "import", "copilot")
	got := readFile(t, ".agnostic-ai/skills/review/SKILL.md")
	if !strings.Contains(got, "x-copilot:\n  allowed-tools: view") {
		t.Errorf("import missed native grant: %s", got)
	}
}

func TestImportCopilot_RevokesPortableGrantsRemovedInSoleWritersFolder(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, copilot, codebuddy]\n")
	const src = ".agnostic-ai/skills/review/SKILL.md"
	writeFile(t, src, "---\nname: review\ndescription: Review.\nallowed-tools: [read]\n---\n\nReview.\n")
	execCLI(t, "sync")
	// Copilot reads the existing Claude file when its own copy is absent.
	if err := os.Remove(".github/skills/review/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".claude/skills/review/SKILL.md", "---\nname: review\ndescription: Review.\n---\n\nReview.\n")
	execCLI(t, "import", "copilot", "--overwrite")
	execCLI(t, "sync")
	for _, dir := range []string{".claude", ".github"} {
		if got := readFile(t, filepath.Join(dir, "skills/review/SKILL.md")); strings.Contains(got, "allowed-tools:") {
			t.Errorf("%s restored a deleted grant: %s", dir, got)
		}
	}
	if got := readFile(t, ".codebuddy/skills/review/SKILL.md"); !strings.Contains(got, "Read") {
		t.Errorf("CodeBuddy lost its portable grant: %s", got)
	}
}
