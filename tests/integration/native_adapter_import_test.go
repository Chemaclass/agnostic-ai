package integration

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func writeNativeProjectFixture(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for path, content := range files {
		path = filepath.Join(dir, path)
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func runNativeProjectFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(builtBinary(t), args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func readNativeProjectJSON[T any](t *testing.T, dir, file string) T {
	t.Helper()
	var data T
	must(t, json.Unmarshal([]byte(readFile(t, filepath.Join(dir, file))), &data))
	return data
}

func TestCopilotImport_DisabledMCPServerSurvivesFreshSync(t *testing.T) {
	const project = "version: 1\ntargets: [copilot]\nbuiltins: []\n"
	source, dest := t.TempDir(), t.TempDir()
	writeNativeProjectFixture(t, source, map[string]string{
		"agnostic-ai.yaml":              project,
		".github/mcp.json":              `{"mcpServers":{"off":{"command":"fixture"},"on":{"command":"fixture"}}}`,
		".github/copilot/settings.json": `{"disabledMcpServers":["off"]}`,
	})
	runNativeProjectFixture(t, source, "import", "copilot")
	files := map[string]string{"agnostic-ai.yaml": project}
	for _, name := range []string{"off", "on"} {
		path := filepath.Join(".agnostic-ai", "mcps", name+".yaml")
		files[path] = readFile(t, filepath.Join(source, path))
	}
	writeNativeProjectFixture(t, dest, files)
	runNativeProjectFixture(t, dest, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dest, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dest, "lint")
	settings := readNativeProjectJSON[struct {
		Disabled []string `json:"disabledMcpServers"`
	}](t, dest, ".github/copilot/settings.json")
	if !slices.Equal(settings.Disabled, []string{"off"}) {
		t.Errorf("disabledMcpServers = %v, want [off]", settings.Disabled)
	}
}

func TestCopilotImport_RepositoryMCPLayouts(t *testing.T) {
	const project = "version: 1\ntargets: [copilot]\nbuiltins: []\n"
	cases := []struct{ name, path, text string }{
		{"wrapped GitHub file", ".github/mcp.json", `{"mcpServers":{"fixture":{"command":"fixture","args":["one argument"]}}}`},
		{"bare GitHub file", ".github/mcp.json", `{"fixture":{"command":"fixture","args":["one argument"]}}`},
		{"root file", ".mcp.json", `{"mcpServers":{"fixture":{"command":"fixture","args":["one argument"]}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeNativeProjectFixture(t, dir, map[string]string{"agnostic-ai.yaml": project, tc.path: tc.text})
			runNativeProjectFixture(t, dir, "import", "copilot")
			assertContains(t, filepath.Join(dir, ".agnostic-ai/mcps/fixture.yaml"), "command: fixture", "one argument")
		})
	}
}

func TestCopilotImport_RepositoryMCPPrecedence(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [copilot]\nbuiltins: []\n",
		".github/mcp.json": `{"mcpServers":{"duplicate":{"command":"github-fixture"},"editor":{"command":"github-fixture"},"shared":{"command":"github-only"}}}`,
		".mcp.json":        `{"mcpServers":{"duplicate":{"command":"root-fixture"},"editor":{"command":"root-fixture"},"local":{"command":"root-only"}}}`,
		".vscode/mcp.json": `{"servers":{"editor":{"command":"editor-fixture"}}}`,
	})
	runNativeProjectFixture(t, dir, "import", "copilot")
	for name, command := range map[string]string{"duplicate": "root-fixture", "editor": "editor-fixture", "shared": "github-only", "local": "root-only"} {
		assertContains(t, filepath.Join(dir, ".agnostic-ai/mcps", name+".yaml"), "command: "+command)
	}
}

func TestAmpImportAndSync_ChooseActiveSettingsFile(t *testing.T) {
	const commented = `{
	  // Keep the project server.
	  "amp.mcpServers": {"active": {"command":"jsonc"},},
	  "amp.tools.disable": ["fixture"],
	}`
	const strict = `{"amp.mcpServers":{"active":{"command":"json"}}}`
	const custom = `{"amp.mcpServers":{"active":{"command":"custom"}}}`
	cases := []struct {
		name, path, want string
		files            map[string]string
	}{
		{"JSONC only", ".amp/settings.jsonc", "jsonc", map[string]string{".amp/settings.jsonc": commented}},
		{"JSON wins", ".amp/settings.json", "json", map[string]string{".amp/settings.jsonc": commented, ".amp/settings.json": strict}},
		{"explicit override", ".amp/custom.jsonc", "custom", map[string]string{".amp/settings.jsonc": commented, ".amp/settings.json": strict, ".amp/custom.jsonc": custom}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			project := "version: 1\ntargets: [amp]\nbuiltins: []\n"
			if tc.want == "custom" {
				project += "outputs:\n  amp:\n    mcp-file: .amp/custom.jsonc\n"
			}
			writeNativeProjectFixture(t, dir, tc.files)
			writeNativeProjectFixture(t, dir, map[string]string{
				"agnostic-ai.yaml":                project,
				".agnostic-ai/mcps/portable.yaml": "name: portable\ncommand: portable\n",
			})
			runNativeProjectFixture(t, dir, "import", "amp")
			assertContains(t, filepath.Join(dir, ".agnostic-ai/mcps/active.yaml"), "command: "+tc.want)
			runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
			runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
			runNativeProjectFixture(t, dir, "lint")
			settings := readNativeProjectJSON[struct {
				Servers  map[string]struct{ Command string } `json:"amp.mcpServers"`
				Disabled []string                            `json:"amp.tools.disable"`
			}](t, dir, tc.path)
			if settings.Servers["active"].Command != tc.want || settings.Servers["portable"].Command != "portable" {
				t.Errorf("servers = %+v, want active %q and portable", settings.Servers, tc.want)
			}
			if tc.want == "jsonc" && !slices.Equal(settings.Disabled, []string{"fixture"}) {
				t.Errorf("amp.tools.disable = %v, want [fixture]", settings.Disabled)
			}
			for path, original := range tc.files {
				if path != tc.path && readFile(t, filepath.Join(dir, path)) != original {
					t.Errorf("inactive %s changed", path)
				}
			}
			if _, hadJSON := tc.files[".amp/settings.json"]; !hadJSON {
				if _, err := os.Stat(filepath.Join(dir, ".amp/settings.json")); !os.IsNotExist(err) {
					t.Errorf("inactive .amp/settings.json should be absent, stat: %v", err)
				}
			}
		})
	}
}

func TestQwenSync_KeepsHandlerArgumentFilters(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":                "version: 1\ntargets: [qwen]\nbuiltins: []\n",
		".agnostic-ai/hooks/command.yaml": "event: PreToolUse\ncommand: fixture\nif: Bash(fixture *)\n",
		".agnostic-ai/hooks/prompt.yaml":  "event: PreToolUse\nx-qwen:\n  type: prompt\n  prompt: Review the fixture.\n  if: Bash(prompt *)\n",
		".agnostic-ai/hooks/http.yaml":    "event: PreToolUse\nx-qwen:\n  type: http\n  url: https://example.test/hook\n  if: Bash(http *)\n",
	})
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	settings := readNativeProjectJSON[struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, If string }
		}
	}](t, dir, ".qwen/settings.json")
	filters := map[string]string{}
	for _, group := range settings.Hooks["PreToolUse"] {
		for _, handler := range group.Hooks {
			filters[handler.Type] = handler.If
		}
	}
	for kind, want := range map[string]string{"command": "Bash(fixture *)", "prompt": "Bash(prompt *)", "http": "Bash(http *)"} {
		if filters[kind] != want {
			t.Errorf("%s filter = %q, want %q", kind, filters[kind], want)
		}
	}
}

func TestZedImportAndSync_KeepsTaskArgumentBoundaries(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [zed]\nbuiltins: []\noutputs:\n  zed:\n    tasks-file: .zed/tasks.json\n",
		".zed/tasks.json": `[
			{"label":"literal","command":"echo","args":["one argument","","end"]},
			{"label":"shell","command":"sh","args":["-c","echo 'one argument'"]}
		]`,
	})
	runNativeProjectFixture(t, dir, "import", "zed")
	must(t, os.Remove(filepath.Join(dir, ".zed/tasks.json")))
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "lint")
	tasks := readNativeProjectJSON[[]struct {
		Label, Command string
		Args           []string
	}](t, dir, ".zed/tasks.json")
	if len(tasks) != 2 {
		t.Fatalf("tasks = %+v, want two", tasks)
	}
	if got := tasks[0]; got.Label != "literal" || got.Command != "echo" || !slices.Equal(got.Args, []string{"one argument", "", "end"}) {
		t.Errorf("literal task = %+v, want echo with three arguments", got)
	}
	if got := tasks[1]; got.Label != "shell" || got.Command != "sh" || !slices.Equal(got.Args, []string{"-c", "echo 'one argument'"}) {
		t.Errorf("shell task = %+v, want the original shell arguments", got)
	}
}

func TestPiImport_SeedsFromActiveRootInstructions(t *testing.T) {
	cases := []struct {
		name, override, plain, portable, want string
	}{
		{name: "override only", override: "Active instructions.\n", want: "Active instructions."},
		{name: "override before plain", override: "Active instructions.\n", plain: "Inactive instructions.\n", want: "Active instructions."},
		{name: "edited copy", override: "<!-- Generated by agnostic-ai. -->\n\nEdited text.\n", portable: "Existing instructions.\n", want: "Existing instructions."},
		{name: "already captured", override: "Active instructions.\n", portable: "Active instructions.\n", want: "Active instructions."},
		{name: "plain only", plain: "Plain instructions.\n", want: "Plain instructions."},
		{name: "existing portable", override: "Active instructions.\n", plain: "Inactive instructions.\n", portable: "Existing portable instructions.\n", want: "Existing portable instructions."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"agnostic-ai.yaml": "version: 1\ntargets: [pi]\nbuiltins: []\n"}
			source := ".agnostic-ai/AGNOSTIC_AI.md"
			for path, content := range map[string]string{
				"AGENTS.override.md": tc.override, "AGENTS.md": tc.plain, source: tc.portable,
			} {
				if content != "" {
					files[path] = content
				}
			}
			writeNativeProjectFixture(t, dir, files)
			out := runNativeProjectFixture(t, dir, "import", "pi")
			if strings.Contains(out, "AGENTS.override.md was not captured") != (tc.portable != "" && tc.portable != tc.override) {
				t.Errorf("unexpected override import report: %s", out)
			}
			if tc.override != "" {
				out = runNativeProjectFixture(t, dir, "sync", "--backup", "--gitignore", "off")
				if strings.Count(out, "Pi reads AGENTS.override.md instead of AGENTS.md") != 1 {
					t.Errorf("expected one override warning: %s", out)
				}
			}
			if got := strings.TrimSpace(readFile(t, filepath.Join(dir, source))); got != tc.want {
				t.Errorf("portable instructions = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPiSync_DoesNotRecommendMovingAnOverrideForUnmanagedInstructions(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":   "version: 1\ntargets: [pi]\nbuiltins: []\nsync:\n  unmanaged: [AGENTS.md]\n",
		"AGENTS.override.md": "Private instructions.\n",
	})
	if out := runNativeProjectFixture(t, dir, "sync", "--gitignore", "off"); strings.Contains(out, "Move the override") {
		t.Errorf("sync will not write the unmanaged file: %s", out)
	}
}

func TestPiImport_UsesTheOverrideInEachDirectory(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":           "version: 1\ntargets: [pi]\nbuiltins: []\n",
		"pkg/AGENTS.md":              "Inactive text.\n",
		"pkg/AGENTS.override.md":     "Active text.\n",
		"pkg/sub/AGENTS.override.md": "## Review guidelines\n\nNested text.\n",
		"other/AGENTS.md":            "Plain text.\n",
	})
	runNativeProjectFixture(t, dir, "import", "pi")
	rules := filepath.Join(dir, ".agnostic-ai/rules")
	assertContains(t, filepath.Join(rules, "pkg.md"), "Active text.", "pkg/**")
	assertContains(t, filepath.Join(rules, "sub.md"), "Nested text.", "pkg/sub/**")
	assertContains(t, filepath.Join(rules, "other.md"), "Plain text.")
	cmd := exec.Command(builtBinary(t), "sync", "--gitignore", "off")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(filepath.ToSlash(string(out)), "Pi reads pkg/AGENTS.override.md instead of pkg/AGENTS.md") {
		t.Errorf("expected a scoped override conflict, got %v: %s", err, out)
	}
}

func TestPiSync_UpdatesScopedInstructionsThroughAnOverrideLink(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [pi]\nbuiltins: []\n",
		"pkg/AGENTS.md":    "Plain text.\n",
	})
	runNativeProjectFixture(t, dir, "import", "pi")
	runNativeProjectFixture(t, dir, "sync", "--backup", "--gitignore", "off")
	testutil.SymlinkOrSkip(t, "AGENTS.md", filepath.Join(dir, "pkg/AGENTS.override.md"))
	rule := filepath.Join(dir, ".agnostic-ai/rules/pkg.md")
	updated := strings.Replace(readFile(t, rule), "Plain text.", "Updated text.", 1)
	must(t, os.WriteFile(rule, []byte(updated), 0o644))
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	assertContains(t, filepath.Join(dir, "pkg/AGENTS.override.md"), "Updated text.")
}

func TestPiImport_UsesPlainInstructionsWhenAnOverrideLinkIsBroken(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":  "version: 1\ntargets: [pi]\nbuiltins: []\n",
		"pkg/sub/AGENTS.md": "Plain text.\n",
	})
	testutil.SymlinkOrSkip(t, "missing.md", filepath.Join(dir, "pkg/sub/AGENTS.override.md"))
	runNativeProjectFixture(t, dir, "import", "pi")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/rules/sub.md"), "Plain text.")
}

func TestPiImport_LeavesSharedReviewSectionsToCodex(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [codex, pi]\nbuiltins: []\n",
		"pkg/AGENTS.md":    "## Review guidelines\n\nCheck errors.\n",
	})
	runNativeProjectFixture(t, dir, "import", "codex")
	runNativeProjectFixture(t, dir, "import", "pi")
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/rules/pkg.md")); !os.IsNotExist(err) {
		t.Errorf("Pi duplicated a Codex review as a rule: %v", err)
	}
}

func TestAiderImport_RecoversConfiguredIgnoreFile(t *testing.T) {
	const project = "version: 1\ntargets: [aider]\nbuiltins: []\noutputs:\n  aider:\n    ignore-file: active.aiderignore\n"
	for _, withDefault := range []bool{false, true} {
		dir := t.TempDir()
		files := map[string]string{
			"agnostic-ai.yaml":                project,
			".aider.conf.yml":                 "aiderignore: active.aiderignore\n",
			"active.aiderignore":              "native.txt\n",
			".agnostic-ai/ignore/portable.md": "---\nname: portable\n---\n\nportable.txt\n",
		}
		if withDefault {
			files[".aiderignore"] = "inactive.txt\n"
		}
		writeNativeProjectFixture(t, dir, files)
		cmd := exec.Command(builtBinary(t), "sync", "--gitignore", "off")
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "AAI-103") {
			t.Fatalf("first sync must protect the hand-authored ignore file, got %v\n%s", err, out)
		}
		runNativeProjectFixture(t, dir, "import", "aider")
		runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
		runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
		runNativeProjectFixture(t, dir, "lint")
		got := readFile(t, filepath.Join(dir, "active.aiderignore"))
		if !strings.Contains(got, "portable.txt") || !strings.Contains(got, "native.txt") || strings.Contains(got, "inactive.txt") {
			t.Errorf("configured ignore file = %q, want only native and portable patterns", got)
		}
	}
}

func TestAiderImport_PreservesPunctuationInIgnoreSourceName(t *testing.T) {
	dir := t.TempDir()
	const path = "notes # history.aiderignore"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [aider]\nbuiltins: []\noutputs:\n  aider:\n    ignore-file: '" + path + "'\n",
		".aider.conf.yml":  "aiderignore: '" + path + "'\n",
		path:               "native.txt\n",
	})
	runNativeProjectFixture(t, dir, "import", "aider")
	data := readFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "aider.md"))
	entry, err := spec.ParseMarkdownBytes(spec.KindIgnore, []byte(data))
	must(t, err)
	if got, want := entry.Meta["description"], "Imported from "+path+"."; got != want {
		t.Errorf("ignore description = %q, want %q", got, want)
	}
}

func TestZedImportAndSync_KeepsExtensionContextSettings(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [zed]\nbuiltins: []\n",
		".zed/settings.json": `{"context_servers":{
			"extension":{"enabled":false,"remote":true,"settings":{"mode":"fixture","labels":["a","b"]}},
			"control":{"command":"fixture","enabled":false}
		}}`,
	})
	runNativeProjectFixture(t, dir, "import", "zed")
	must(t, os.Remove(filepath.Join(dir, ".zed/settings.json")))
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "lint")
	settings := readNativeProjectJSON[struct {
		Servers map[string]struct {
			Enabled, Remote bool
			Command         string
			Settings        struct {
				Mode   string
				Labels []string
			}
		} `json:"context_servers"`
	}](t, dir, ".zed/settings.json")
	if got := settings.Servers["extension"]; got.Enabled || !got.Remote || got.Settings.Mode != "fixture" || !slices.Equal(got.Settings.Labels, []string{"a", "b"}) {
		t.Errorf("extension settings = %+v, want the disabled remote fixture settings", got)
	}
	if got := settings.Servers["control"]; got.Enabled || got.Command != "fixture" {
		t.Errorf("command control = %+v, want the disabled fixture command", got)
	}
}

func TestKimiSkillDiscovery_ReportsNestedProjectOutput(t *testing.T) {
	root := t.TempDir()
	testutil.RunGit(t, root, "init", "-q")
	project := filepath.Join(root, "packages", "api")
	const skill = "---\nname: probe\ndescription: Check a fixture.\n---\n\nRead a fixture.\n"
	writeNativeProjectFixture(t, project, map[string]string{
		"agnostic-ai.yaml":                   "version: 1\ntargets: [kimi]\nbuiltins: []\n",
		".agnostic-ai/skills/probe/SKILL.md": skill,
	})
	const prefix = "Kimi Code loads project skills from the Git root"
	const nested = "packages/api/.kimi-code/skills"
	for _, phase := range [][]string{{"--plan"}, {}, {"--check"}} {
		out := runNativeProjectFixture(t, project, append([]string{"sync", "--gitignore", "off"}, phase...)...)
		if strings.Count(out, prefix) != 1 || !strings.Contains(out, nested) {
			t.Errorf("sync %v must report where Kimi reads skills once:\n%s", phase, out)
		}
	}
	for _, phase := range []string{"--plan", "--check"} {
		out := runNativeProjectFixture(t, project, "sync", "--gitignore", "off", phase, "--json")
		type note struct {
			Target  string
			Message string
		}
		var result struct{ Notes []note }
		must(t, json.Unmarshal([]byte(out), &result))
		if !slices.ContainsFunc(result.Notes, func(note note) bool {
			return note.Target == "kimi" && strings.Contains(note.Message, prefix) && strings.Contains(note.Message, nested)
		}) {
			t.Errorf("sync %s --json omitted the Kimi note:\n%s", phase, out)
		}
	}
	assertContains(t, filepath.Join(project, ".kimi-code/skills/probe/SKILL.md"), "Read a fixture.")
	if _, err := os.Stat(filepath.Join(root, ".kimi-code/skills")); !os.IsNotExist(err) {
		t.Errorf("sync must not write Kimi skills outside the configured project: %v", err)
	}
}

func TestKimiImport_ReadsBothProjectSkillDirectories(t *testing.T) {
	dir := t.TempDir()
	testutil.RunGit(t, dir, "init", "-q")
	skill := func(name, details string) string {
		return "---\nname: " + name + "\ndescription: " + name + " fixture.\n---\n\n" + details + "\n"
	}
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":                   "version: 1\ntargets: [kimi]\nbuiltins: []\n",
		".kimi-code/skills/branded/SKILL.md": skill("branded", "Branded installation."),
		".kimi-code/skills/shared/SKILL.md":  skill("shared", "Branded copy."),
		".agents/skills/generic/SKILL.md":    skill("generic", "Shared installation."),
		".agents/skills/shared/SKILL.md":     skill("shared", "Shared copy."),
		".agents/skills/another/SKILL.md":    skill("shared", "Shared copy under a different directory name."),
		".agents/skills/another/0-notes.md":  "Bundled with the duplicate.\n",
	})
	out := runNativeProjectFixture(t, dir, "import", "kimi")
	for path, want := range map[string]string{"branded": "Branded installation.", "generic": "Shared installation.", "shared": "Branded copy."} {
		assertContains(t, filepath.Join(dir, ".agnostic-ai/skills", path, "SKILL.md"), want)
	}
	if !strings.Contains(out, ".agents/skills/shared") || !strings.Contains(out, ".kimi-code/skills/shared") {
		t.Errorf("import must report which duplicate it kept:\n%s", out)
	}
	if !strings.Contains(out, ".agents/skills/another") {
		t.Errorf("import must report duplicates with a different directory name:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "skills", "another")); !os.IsNotExist(err) {
		t.Errorf("import must skip the whole duplicate directory: %v", err)
	}
}

func TestTraeImport_PreservesModuleRulesAndNestedCommands(t *testing.T) {
	dir := t.TempDir()
	command := func(name string) string {
		return "---\nname: " + name + "\ndescription: Check a fixture.\n---\n\nRun the " + name + " fixture.\n"
	}
	const rootRule = ".trae/rules/root-control.md"
	const moduleRule = "modules/api/.trae/rules/api-note.md"
	const rootCommand = ".trae/commands/root-verify.md"
	const moduleCommand = ".trae/commands/module/build.md"
	const deepCommand = ".trae/commands/module/layers/api/test.md"
	const ignoredCommand = ".trae/commands/module/layers/api/deep/ignored.md"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [trae]\nbuiltins: []\n",
		rootRule:           "Root context.\n",
		moduleRule:         "API context.\n",
		rootCommand:        command("root-verify"),
		moduleCommand:      command("module-build"),
		deepCommand:        command("api-test"),
		ignoredCommand:     command("ignored"),
	})
	runNativeProjectFixture(t, dir, "import", "trae")
	for path, message := range map[string]string{
		".agnostic-ai/rules/root-control.md":              "Root context.",
		".agnostic-ai/rules/modules/api/api-note.md":      "API context.",
		".agnostic-ai/commands/root-verify.md":            "name: root-verify",
		".agnostic-ai/commands/module/build.md":           "name: module-build",
		".agnostic-ai/commands/module/layers/api/test.md": "name: api-test",
	} {
		assertContains(t, filepath.Join(dir, path), message)
	}
	for _, path := range []string{rootRule, moduleRule, rootCommand, moduleCommand, deepCommand, ignoredCommand} {
		must(t, os.Remove(filepath.Join(dir, path)))
	}
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "lint")
	assertContains(t, filepath.Join(dir, rootRule), "Root context.")
	assertContains(t, filepath.Join(dir, moduleRule), "API context.")
	for path, name := range map[string]string{rootCommand: "root-verify", moduleCommand: "module-build", deepCommand: "api-test"} {
		path = filepath.Join(dir, path)
		assertContains(t, path, "name: "+name, "Run the "+name+" fixture.")
		assertAbsent(t, path, "command-file")
	}
	if _, err := os.Stat(filepath.Join(dir, ignoredCommand)); !os.IsNotExist(err) {
		t.Errorf("a command below four levels must stay outside sync: %v", err)
	}
}

func TestTraeImport_KeepsRootCommandOnNestedIdentityCollision(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":               "version: 1\ntargets: [trae]\nbuiltins: []\n",
		".trae/commands/a/check.md":      "---\nname: shared\ndescription: Nested.\n---\nNested.\n",
		".trae/commands/root.md":         "---\nname: shared\ndescription: Root.\n---\nRoot.\n",
		".trae/commands/module/other.md": "---\nname: other\ndescription: Other.\n---\nOther.\n",
		".trae/mcp.json":                 `{"mcpServers":{"fixture":{"command":"fixture-server"}}}`,
	})
	cmd := exec.Command(builtBinary(t), "import", "trae")
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("a command name clash must not stop the import: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "skipped "+filepath.ToSlash(".trae/commands/a/check.md")) || !strings.Contains(string(out), `command "shared" was kept from `) {
		t.Errorf("import must report the skipped nested command, got:\n%s", out)
	}
	assertContains(t, filepath.Join(dir, ".agnostic-ai/commands/root.md"), "Root.")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/commands/module/other.md"), "Other.")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/mcps/fixture.yaml"), "fixture-server")
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/commands/a/check.md")); !os.IsNotExist(err) {
		t.Errorf("the nested command that lost the name must not be written: %v", err)
	}
}

func TestCodeBuddySync_PreservesProjectNativeHandlersAndPromptExpansion(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":                  "version: 1\ntargets: [codebuddy]\nbuiltins: []\n",
		".agnostic-ai/hooks/http.yaml":      "event: PreToolUse\ntargets: [codebuddy]\ntype: http\nurl: https://example.invalid/fixture\nmethod: POST\ntimeout: 6\n",
		".agnostic-ai/hooks/agent.yaml":     "event: Stop\ntargets: [codebuddy]\ntype: agent\nprompt: Return the fixture marker.\ntimeout: 6\n",
		".agnostic-ai/hooks/expansion.yaml": "event: UserPromptExpansion\ntargets: [codebuddy]\ncommand: fixture\n",
	})
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "validate")
	settings := readNativeProjectJSON[struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type, URL, Method, Prompt, Command string
				Timeout                            int
			}
		}
	}](t, dir, ".codebuddy/settings.json")
	for event, kind := range map[string]string{"PreToolUse": "http", "Stop": "agent", "UserPromptExpansion": "command"} {
		groups := settings.Hooks[event]
		if len(groups) != 1 || len(groups[0].Hooks) != 1 {
			t.Errorf("%s has unexpected groups: %+v", event, groups)
			continue
		}
		handler := groups[0].Hooks[0]
		if handler.Type != kind ||
			kind == "http" && (handler.URL != "https://example.invalid/fixture" || handler.Method != http.MethodPost || handler.Timeout != 6) ||
			kind == "agent" && (handler.Prompt != "Return the fixture marker." || handler.Timeout != 6) ||
			kind == "command" && handler.Command != "fixture" {
			t.Errorf("%s handler = %+v, want the native %s fixture", event, handler, kind)
		}
	}
}

func TestAugmentImport_ReconstructsProjectMCPAndHooks(t *testing.T) {
	dir := t.TempDir()
	const settingsPath = ".augment/settings.json"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [augment]\nbuiltins: []\n",
		settingsPath: `{
			"mcpServers":{
				"fixture":{"command":"fixture","args":["one argument","--api-key","${FIXTURE_API_KEY}"],"disabled":true},
				"remote":{"url":"https://example.invalid/fixture","headers":{"Authorization":"Bearer ${FIXTURE_API_KEY}"},"disabled":true}
			},
			"hooks":{"PreToolUse":[{"matcher":"read","hooks":[{"type":"command","command":"fixture","args":["one argument","--password","${FIXTURE_PASSWORD}"],"timeout":1250}]}]},
			"workspaceDisplay":"fixture"
		}`,
	})
	want := readNativeProjectJSON[map[string]json.RawMessage](t, dir, settingsPath)
	runNativeProjectFixture(t, dir, "import", "augment")
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	inPlace := readNativeProjectJSON[map[string]json.RawMessage](t, dir, settingsPath)
	if got := strings.TrimSpace(string(inPlace["workspaceDisplay"])); got != `"fixture"` {
		t.Errorf("sync changed an unrelated workspace setting: %s", got)
	}
	must(t, os.Remove(filepath.Join(dir, settingsPath)))
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "lint")
	fresh := readNativeProjectJSON[map[string]json.RawMessage](t, dir, settingsPath)
	for _, field := range []string{"mcpServers", "hooks"} {
		var expected, actual any
		must(t, json.Unmarshal(want[field], &expected))
		must(t, json.Unmarshal(fresh[field], &actual))
		got, err := json.Marshal(actual)
		must(t, err)
		reference, err := json.Marshal(expected)
		must(t, err)
		if string(got) != string(reference) {
			t.Errorf("%s = %s, want %s", field, got, reference)
		}
	}
}

func TestAugmentImport_LeavesPortableAndLocalEntriesWithTheirOwners(t *testing.T) {
	dir := t.TempDir()
	const settingsPath = ".augment/settings.json"
	const overlayPath = ".agnostic-ai/settings/augment-native.yaml"
	const mcpPath = ".agnostic-ai/mcps/portable.yaml"
	const hookPath = ".agnostic-ai/hooks/check.yaml"
	const localHookPath = ".agnostic-ai/local/hooks/private.yaml"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [augment]\nbuiltins: []\n",
		mcpPath:            "command: portable-mcp-before\n",
		hookPath:           "event: PreToolUse\nmatcher: read\ncommand: portable-hook-before\n",
		localHookPath:      "event: PreToolUse\nmatcher: read\ncommand: local-hook-before\n",
	})
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	doc := readNativeProjectJSON[map[string]any](t, dir, settingsPath)
	doc["mcpServers"].(map[string]any)["imported"] = map[string]any{"command": "imported-mcp"}
	group := doc["hooks"].(map[string]any)["PreToolUse"].([]any)[0].(map[string]any)
	group["hooks"] = append(group["hooks"].([]any), map[string]any{"type": "command", "command": "imported-hook"})
	data, err := json.Marshal(doc)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, settingsPath), data, 0o644))

	overlay := filepath.Join(dir, overlayPath)
	runNativeProjectFixture(t, dir, "import", "augment")
	assertContains(t, overlay, "imported-mcp", "imported-hook")
	for _, command := range []string{"portable-mcp-before", "portable-hook-before", "local-hook-before"} {
		assertAbsent(t, overlay, command)
	}
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	addAugmentNativeFixtureHook(t, dir, "imported-after-sync")
	runNativeProjectFixture(t, dir, "import", "augment", "--overwrite")
	assertContains(t, overlay, "imported-hook", "imported-after-sync")
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	wantOverlay := readFile(t, overlay)
	writeNativeProjectFixture(t, dir, map[string]string{
		mcpPath:  "command: portable-mcp-after\n",
		hookPath: "event: PreToolUse\nmatcher: read\ncommand: portable-hook-after\n",
	})
	runNativeProjectFixture(t, dir, "import", "augment")
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	settings := filepath.Join(dir, settingsPath)
	assertContains(t, settings, "portable-mcp-after", "portable-hook-after", "local-hook-before", "imported-mcp", "imported-hook")
	assertAbsent(t, settings, "portable-mcp-before")
	assertAbsent(t, settings, "portable-hook-before")

	for _, path := range []string{mcpPath, hookPath, localHookPath} {
		must(t, os.Remove(filepath.Join(dir, path)))
	}
	runNativeProjectFixture(t, dir, "import", "augment")
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	assertContains(t, settings, "imported-mcp", "imported-hook")
	for _, command := range []string{"portable-mcp-after", "portable-hook-after", "local-hook-before"} {
		assertAbsent(t, settings, command)
	}
	if got := readFile(t, overlay); got != wantOverlay {
		t.Error("re-import changed the native-only settings")
	}
}

func addAugmentNativeFixtureHook(t *testing.T, dir, command string) {
	t.Helper()
	const path = ".augment/settings.json"
	doc := readNativeProjectJSON[map[string]any](t, dir, path)
	hooks := doc["hooks"].(map[string]any)
	hooks["SessionEnd"] = []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command}}}}
	data, err := json.Marshal(doc)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, path), data, 0o644))
}

func TestAugmentImport_RefusesConcurrentNativeAndPortableHookChanges(t *testing.T) {
	const portable = ".agnostic-ai/hooks/probe.yaml"
	const overlay = ".agnostic-ai/settings/augment-native.yaml"
	const projectLock = config.SourceBaseDir + "/" + config.ProjectLockName
	const spec = "event: PreToolUse\nmatcher: read\ncommand: "
	for _, change := range []string{"rename", "delete"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			writeNativeProjectFixture(t, dir, map[string]string{
				"agnostic-ai.yaml": "version: 1\ntargets: [augment]\nbuiltins: []\n",
				portable:           spec + "portable-hook-before\n",
			})
			runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
			addAugmentNativeFixtureHook(t, dir, "native-only-fixture")
			if change == "delete" {
				must(t, os.Remove(filepath.Join(dir, portable)))
			} else {
				must(t, os.WriteFile(filepath.Join(dir, portable), []byte(spec+"portable-hook-after\n"), 0o644))
			}
			before := snapFiles(t, dir)
			delete(before, projectLock)
			cmd := exec.Command(builtBinary(t), "import", "augment", "--overwrite")
			cmd.Dir = dir
			cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "native hooks and Augment specs both changed") {
				t.Errorf("import should refuse ambiguous hook ownership, got %v\n%s", err, out)
			}
			after := snapFiles(t, dir)
			delete(after, projectLock)
			if _, wroteOverlay := after[overlay]; wroteOverlay {
				t.Error("refused import created a native overlay spec")
			}
			if !sameAugmentImportFiles(before, after, false) {
				t.Error("refused import changed project contents outside runtime bookkeeping")
			}
		})
	}
}

func TestAugmentImport_RefusesNativeConflictsWithPortableOwners(t *testing.T) {
	for _, tc := range []struct{ name, path, spec, settings, conflict string }{
		{"MCP server map", ".agnostic-ai/settings/probe.yaml", "x-augment:\n  mcpServers: []\n",
			`{"mcpServers":{"probe":{"command":"native-fixture"}}}`, "MCP servers conflict"},
		{"MCP server", ".agnostic-ai/mcps/probe.yaml", "command: portable-fixture\n",
			`{"mcpServers":{"probe":{"command":"native-fixture"}}}`, `MCP server "probe" conflicts`},
		{"hook list", ".agnostic-ai/hooks/probe.yaml", "event: PreToolUse\nmatcher: read\ncommand: fixture\n",
			`{"hooks":{"PreToolUse":{"command":"fixture"}}}`, "PreToolUse hooks conflict"},
		{"hook", ".agnostic-ai/hooks/probe.yaml", "event: PreToolUse\nmatcher: read\ncommand: fixture\ntimeout: 2\n",
			`{"hooks":{"PreToolUse":[{"matcher":"read","hooks":[{"type":"command","command":"fixture","timeout":1250}]}]}}`, "PreToolUse hook conflicts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeNativeProjectFixture(t, dir, map[string]string{
				"agnostic-ai.yaml":       "version: 1\ntargets: [augment]\nbuiltins: []\n",
				".augment/settings.json": tc.settings,
				tc.path:                  tc.spec,
			})
			before := snapFiles(t, dir)
			cmd := exec.Command(builtBinary(t), "import", "augment", "--overwrite")
			cmd.Dir = dir
			cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Error("import should refuse the native conflict")
			}
			for _, want := range []string{".augment/settings.json", tc.conflict + " with an existing Augment spec", "Edit or remove", "agnostic-ai import augment"} {
				if !strings.Contains(filepath.ToSlash(string(out)), want) {
					t.Errorf("conflict report missing %q: %s", want, out)
				}
			}
			if !sameAugmentImportFiles(before, snapFiles(t, dir), false) {
				t.Error("refused import changed portable or native files")
			}
		})
	}
}

func TestAugmentImport_RefusesLiteralNativeCredentialsBeforeWrites(t *testing.T) {
	const dummy = "FixtureValue742"
	const settingsPath = ".augment/settings.json"
	cases := []struct{ name, section, data string }{
		{"stdio argument", "mcpServers", `{"fixture":{"command":"fixture","args":["--api-key","` + dummy + `"],"disabled":true}}`},
		{"nested hook argument", "hooks", `{"PreToolUse":[{"matcher":"read","hooks":[{"type":"command","command":"fixture","args":["--password","` + dummy + `"]}]}]}`},
		{"header argument", "mcpServers", `{"fixture":{"command":"fixture","args":["--header","Authorization: Bearer ` + dummy + `"],"disabled":true}}`},
		{"remote URL", "mcpServers", `{"fixture":{"url":"https://example.invalid/fixture?token=` + dummy + `","disabled":true}}`},
		{"remote header", "mcpServers", `{"fixture":{"url":"https://example.invalid/fixture","headers":{"X-API-Key":"` + dummy + `"},"disabled":true}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeNativeProjectFixture(t, dir, map[string]string{
				"agnostic-ai.yaml":             "version: 1\ntargets: [augment]\nbuiltins: []\n",
				settingsPath:                   `{"` + tc.section + `":` + tc.data + `,"defaultModel":"fixture-model"}`,
				".augment/agents/probe.md":     "---\nname: probe\ndescription: Probe.\n---\nNative fixture.\n",
				".agnostic-ai/agents/probe.md": "---\nname: probe\ndescription: Probe.\n---\nOriginal fixture.\n",
			})
			before := snapFiles(t, dir)
			for _, flags := range [][]string{{"--dry-run", "--diff"}, {"--overwrite"}} {
				cmd := exec.Command(builtBinary(t), append([]string{"import", "augment"}, flags...)...)
				cmd.Dir = dir
				cmd.Env = append(cmd.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
				out, err := cmd.CombinedOutput()
				message := string(out)
				if strings.Contains(message, dummy) {
					t.Errorf("import %v disclosed the dummy credential", flags)
				}
				if err == nil || !strings.Contains(message, tc.section+" holds a literal credential") {
					t.Errorf("import %v should refuse the credential in %s, got %v", flags, tc.section, err)
				}
				if !sameAugmentImportFiles(before, snapFiles(t, dir), flags[0] == "--dry-run") {
					t.Errorf("import %v changed the project", flags)
				}
				if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/settings")); !os.IsNotExist(err) {
					t.Errorf("import %v should leave the settings directory absent, got %v", flags, err)
				}
			}
		})
	}
}

func sameAugmentImportFiles(before, after map[string]string, dryRun bool) bool {
	if !dryRun && runtime.GOOS == "windows" {
		// A refused live import leaves the runtime lock and its ignore entries on Windows.
		const lock = config.SourceBaseDir + "/" + config.ProjectLockName
		before, after = maps.Clone(before), maps.Clone(after)
		delete(before, lock)
		delete(after, lock)
		if _, existed := before[".gitignore"]; !existed {
			delete(after, ".gitignore")
		}
	}
	return maps.Equal(before, after)
}

func TestOpenCodeImport_ReadsRootAndDirectoryConfigurations(t *testing.T) {
	const project = "version: 1\ntargets: [opencode]\nbuiltins: []\n"
	const model = `"model":"example/test","permission":{"edit":"ask"},"mcp":{"fixture":{"type":"local","command":["fixture"],"enabled":false}}`
	for _, path := range []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			text := "{" + model + "}"
			if strings.HasSuffix(path, ".jsonc") {
				text = "{ // configured by the team\n" + model + ",\n}"
			}
			writeNativeProjectFixture(t, dir, map[string]string{"agnostic-ai.yaml": project, path: text})
			runNativeProjectFixture(t, dir, "import", "opencode")
			settings := filepath.Join(dir, ".agnostic-ai/settings/opencode.yaml")
			edited := strings.Replace(readFile(t, settings), "example/test", "example/edited", 1)
			must(t, os.WriteFile(settings, []byte(edited), 0o644))
			out := runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
			if path != "opencode.json" {
				if strings.Count(out, path+" takes precedence over opencode.json") != 1 {
					t.Errorf("expected one OpenCode precedence warning for %s: %s", path, out)
				}
				if got := readFile(t, filepath.Join(dir, path)); got != text {
					t.Errorf("sync changed %s: %s", path, got)
				}
			}
			runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
			runNativeProjectFixture(t, dir, "lint")
			data := readNativeProjectJSON[struct {
				Model      string
				Permission map[string]string
				MCP        map[string]struct {
					Command []string
					Enabled bool
				}
			}](t, dir, "opencode.json")
			if data.Model != "example/edited" || data.Permission["edit"] != "ask" {
				t.Errorf("import lost model or edit permission: %+v", data)
			}
			if got := data.MCP["fixture"]; got.Enabled || !slices.Equal(got.Command, []string{"fixture"}) {
				t.Errorf("import lost the disabled project server: %+v", got)
			}
		})
	}
}

func TestOpenCodeImport_MergesProjectLayersInLoadOrder(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":         "version: 1\ntargets: [opencode]\nbuiltins: []\n",
		"opencode.json":            `{"model":"example/root","mcp":{"fixture":{"type":"local","command":["fixture"],"enabled":true}}}`,
		"opencode.jsonc":           `{"model":"example/root-jsonc","permission":{"edit":"ask"}}`,
		".opencode/opencode.json":  `{"model":"example/directory","mcp":{"fixture":{"enabled":false}}}`,
		".opencode/opencode.jsonc": `{"model":"example/directory-jsonc"}`,
	})
	runNativeProjectFixture(t, dir, "import", "opencode")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/settings/opencode.yaml"), "example/directory-jsonc")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/settings/permissions-opencode.yaml"), "ask:", "- edit")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/mcps/fixture.yaml"), "command: fixture", "disabled: true")
}

func TestOpenCodeSync_WarnsForAbsoluteProjectOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.ToSlash(filepath.Join(dir, "opencode.json"))
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [opencode]\nbuiltins: []\noutputs:\n  opencode:\n    mcp-file: " + path + "\n",
		"opencode.jsonc":   `{"model":"example/native"}`,
	})
	runNativeProjectFixture(t, dir, "import", "opencode")
	out := runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	if !strings.Contains(out, "opencode.jsonc takes precedence over opencode.json") {
		t.Errorf("missing OpenCode precedence warning for absolute output: %s", out)
	}
}

func TestOpenCodeSync_IgnoresALinkToTheManagedConfig(t *testing.T) {
	dir := t.TempDir()
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":                    "version: 1\ntargets: [opencode]\nbuiltins: []\n",
		".agnostic-ai/settings/opencode.yaml": "model: example\n",
	})
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	testutil.SymlinkOrSkip(t, "opencode.json", filepath.Join(dir, "opencode.jsonc"))
	out := runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	if strings.Contains(out, "takes precedence") {
		t.Errorf("a link to the managed config cannot override it: %s", out)
	}
}
