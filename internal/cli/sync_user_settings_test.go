package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const userDefaultsSettings = `model:
  claude: opus
  codex: gpt-6-luna
effort:
  claude: high
  codex: high
`

const handWrittenCodexConfig = `# Personal Codex config
approval_policy = "on-request" # asked every time

[projects."/src/app"]
trust_level = "trusted"

# MCP servers
[mcp_servers.docs]
command = "docs-mcp"
args = ["--port", "[8080]"]
`

const handWrittenClaudeSettings = `{
  "theme": "dark",
  "permissions": {
    "allow": ["Bash(ls:*)"]
  }
}
`

func TestSyncUser_SettingsWriteModelAndEffortKeys(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "settings", "defaults.yaml")
	writeFile(t, spec, userDefaultsSettings)
	codexPath := filepath.Join(home, ".codex", "config.toml")
	claudePath := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, codexPath, handWrittenCodexConfig)
	writeFile(t, claudePath, handWrittenClaudeSettings)

	if _, warnings, err := runUserAgentTest("--only", "codex,claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	wantCodex := `# Personal Codex config
approval_policy = "on-request" # asked every time
model = "gpt-6-luna"
model_reasoning_effort = "high"

[projects."/src/app"]
trust_level = "trusted"

# MCP servers
[mcp_servers.docs]
command = "docs-mcp"
args = ["--port", "[8080]"]
`
	if got := readFile(t, codexPath); got != wantCodex {
		t.Errorf("config.toml:\n%s\nwant:\n%s", got, wantCodex)
	}
	var claudeDoc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, claudePath)), &claudeDoc); err != nil {
		t.Fatal(err)
	}
	if claudeDoc["model"] != "opus" || claudeDoc["effortLevel"] != "high" || claudeDoc["theme"] != "dark" || claudeDoc["permissions"] == nil {
		t.Errorf("settings.json = %v", claudeDoc)
	}

	claudeFirst := readFile(t, claudePath)
	out, _, err := runUserAgentTest("--only", "codex,claude", "--dry-run")
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if strings.Contains(out, "config.toml") || strings.Contains(out, "settings.json") {
		t.Errorf("second run must plan no settings write:\n%s", out)
	}
	if _, _, err := runUserAgentTest("--only", "codex,claude"); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if got := readFile(t, codexPath); got != wantCodex {
		t.Errorf("second sync changed config.toml:\n%s", got)
	}
	if got := readFile(t, claudePath); got != claudeFirst {
		t.Errorf("second sync changed settings.json:\n%s", got)
	}
	if _, _, err := runUserAgentTest("--only", "codex,claude", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}

	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "codex,claude"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, warnings)
	}
	if got := readFile(t, codexPath); got != handWrittenCodexConfig {
		t.Errorf("removal must restore config.toml:\n%s\nwant:\n%s", got, handWrittenCodexConfig)
	}
	if got := readFile(t, claudePath); got != handWrittenClaudeSettings {
		t.Errorf("removal must restore settings.json:\n%s\nwant:\n%s", got, handWrittenClaudeSettings)
	}
}

func TestSyncUser_SettingsNoteHatchShapeReplacement(t *testing.T) {
	for _, tc := range []struct {
		name, target, settings, key, spec, value string
		dryRun, note                             bool
	}{
		{
			name: "object replaces model", target: "claude", settings: ".claude/settings.json", key: "model",
			spec: "model: claude-opus-4-8\nx-claude:\n  model:\n    name: x\n", value: `{"name":"x"}`, note: true,
		},
		{
			name: "string replaces model", target: "claude", settings: ".claude/settings.json", key: "model",
			spec: "model: claude-opus-4-8\nx-claude:\n  model: other-model\n", value: `"other-model"`,
		},
		{
			name: "dry run", target: "claude", settings: ".claude/settings.json", key: "model",
			spec: "model: claude-opus-4-8\nx-claude:\n  model:\n    name: x\n", dryRun: true, note: true,
		},
		{
			name: "list replaces another target's model", target: "pi", settings: ".pi/agent/settings.json", key: "defaultModel",
			spec: "model: opus\nx-pi:\n  defaultModel: [x]\n", value: `["x"]`, note: true,
		},
		{
			name: "list replaces a model object", target: "qwen", settings: ".qwen/settings.json", key: "model",
			spec: "model: opus\neffort: high\nx-qwen:\n  model: [x]\n", value: `["x"]`, note: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			writeFile(t, filepath.Join(source, "settings", "model.yaml"), tc.spec)
			args := []string{"-t", tc.target}
			if tc.dryRun {
				args = append(args, "--dry-run")
			}
			out, warnings, err := runUserAgentTest(args...)
			if err != nil {
				t.Fatalf("sync: %v\n%s", err, warnings)
			}
			if tc.note {
				want := "x-" + tc.target + "." + tc.key + " holds a different shape, so the hatch value replaces it instead of merging with it"
				if count := strings.Count(out+warnings, want); count != 1 {
					t.Errorf("got %d notes for %q, want 1:\n%s%s", count, want, out, warnings)
				}
			} else if strings.Contains(out+warnings, "holds a different shape") {
				t.Errorf("same-shaped settings should not warn:\n%s%s", out, warnings)
			}
			path := filepath.Join(home, filepath.FromSlash(tc.settings))
			if tc.dryRun {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("dry run wrote %s: %v", path, err)
				}
				return
			}
			var settings map[string]any
			if err := json.Unmarshal([]byte(readFile(t, path)), &settings); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(settings[tc.key])
			if err != nil || string(raw) != tc.value {
				t.Errorf("%s = %s, want %s (marshal error %v)", tc.key, raw, tc.value, err)
			}
		})
	}
}

func TestSyncUser_SettingsCreateMissingCodexConfig(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), userDefaultsSettings)

	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	want := "model = \"gpt-6-luna\"\nmodel_reasoning_effort = \"high\"\n"
	if got := readFile(t, filepath.Join(home, ".codex", "config.toml")); got != want {
		t.Errorf("config.toml = %q, want %q", got, want)
	}
}

func TestSyncUser_SettingsAdoptMatchingValue(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), "model:\n  codex: gpt-6-luna\n")
	codexPath := filepath.Join(home, ".codex", "config.toml")
	existing := "model = \"gpt-6-luna\" # picked in /model\n\n[profiles.fast]\nmodel = \"mini\"\n"
	writeFile(t, codexPath, existing)

	_, warnings, err := runUserAgentTest("--only", "codex")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if !strings.Contains(warnings, "adopted "+codexPath+" model") {
		t.Errorf("adoption must be named:\n%s", warnings)
	}
	if got := readFile(t, codexPath); got != existing {
		t.Errorf("adoption must not rewrite the file:\n%s", got)
	}
}

func TestSyncUser_SettingsConflictStopsUnlessBackup(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "settings", "defaults.yaml")
	writeFile(t, spec, "model:\n  codex: gpt-6-luna\n")
	codexPath := filepath.Join(home, ".codex", "config.toml")
	existing := "model = \"gpt-6-sol\" # picked in /model\nsandbox_mode = \"workspace-write\"\n"
	writeFile(t, codexPath, existing)

	_, _, err := runUserAgentTest("--only", "codex")
	if err == nil {
		t.Fatal("a hand-set value must stop the run")
	}
	for _, want := range []string{codexPath, "model", `"gpt-6-sol"`, `"gpt-6-luna"`, `codex: "gpt-6-sol"`, spec, "--backup"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if got := readFile(t, codexPath); got != existing {
		t.Errorf("a stopped run must write nothing:\n%s", got)
	}

	if _, warnings, err := runUserAgentTest("--only", "codex", "--backup"); err != nil {
		t.Fatalf("backup sync: %v\n%s", err, warnings)
	}
	want := "model = \"gpt-6-luna\" # picked in /model\nsandbox_mode = \"workspace-write\"\n"
	if got := readFile(t, codexPath); got != want {
		t.Errorf("config.toml = %q, want %q", got, want)
	}
	if got := readFile(t, codexPath+".bak"); got != existing {
		t.Errorf(".bak = %q, want the original", got)
	}

	// The /model picker saving a new choice is drift, caught by the
	// next run rather than overwritten.
	writeFile(t, codexPath, "model = \"gpt-6-mini\"\nsandbox_mode = \"workspace-write\"\n")
	if _, _, err := runUserAgentTest("--only", "codex", "--check"); err == nil {
		t.Error("check must fail on a changed managed key")
	}
	if _, _, err := runUserAgentTest("--only", "codex"); err == nil || !strings.Contains(err.Error(), `codex: "gpt-6-mini"`) {
		t.Errorf("sync must stop and print the adopting spec line: %v", err)
	}
}

func TestSyncUser_SettingsLocalLayerWins(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), userDefaultsSettings)
	writeFile(t, filepath.Join(source, "local", "settings", "machine.yaml"), "model:\n  codex: gpt-6-mini\n")

	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	want := "model = \"gpt-6-mini\"\nmodel_reasoning_effort = \"high\"\n"
	if got := readFile(t, filepath.Join(home, ".codex", "config.toml")); got != want {
		t.Errorf("config.toml = %q, want %q", got, want)
	}
}

func TestSyncUser_SettingsKeepClaudeHooks(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), userDefaultsSettings)
	writeFile(t, filepath.Join(source, "hooks", "fmt.yaml"), "event: PostToolUse\nmatcher: Edit\ncommand: gofmt -l .\n")

	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".claude", "settings.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["model"] != "opus" || doc["effortLevel"] != "high" || doc["hooks"] == nil {
		t.Errorf("settings.json must carry both hooks and settings: %v", doc)
	}
	if _, _, err := runUserAgentTest("--only", "claude", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}
}

func TestSyncUser_SettingsNotesWhatItCannotWrite(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), `model: opus
effort:
  claude: max
permissions:
  allow: [Read]
x-claude:
  theme: dark
  hooks:
    Stop: []
`)
	_, warnings, err := runUserAgentTest("--only", "claude,gemini")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	for _, want := range []string{"permissions", "x-claude.hooks", "max", "gemini"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings lack %q:\n%s", want, warnings)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".claude", "settings.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	permissions, _ := doc["permissions"].(map[string]any)
	if doc["model"] != "opus" || doc["effortLevel"] != nil || !reflect.DeepEqual(permissions, map[string]any{"allow": []any{"Read"}}) || doc["hooks"] != nil || doc["theme"] != "dark" {
		t.Errorf("settings.json = %v", doc)
	}
}

func TestSyncUser_SettingsReplaceLastClaudeHook(t *testing.T) {
	home, source := userAgentTestHome(t)
	hook := filepath.Join(source, "hooks", "start.yaml")
	writeFile(t, hook, "event: SessionStart\ncommand: echo hi\n")
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), "model: opus\n")
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("second sync: %v\n%s", err, warnings)
	}
	got := readFile(t, filepath.Join(home, ".claude", "settings.json"))
	if strings.Contains(got, "hooks") || strings.Contains(got, "AGNOSTIC_AI_TARGET") || !strings.Contains(got, `"model": "opus"`) {
		t.Errorf("the removed hook must go and the model stay:\n%s", got)
	}
	if _, _, err := runUserAgentTest("--only", "claude", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}
}

func TestSyncUser_DryRunNamesHookWriteBesideAdoptedSetting(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), "model:\n  claude: opus\n")
	settings := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, settings, "{\n  \"model\": \"opus\"\n}\n")
	writeFile(t, filepath.Join(source, "hooks", "start.yaml"), "event: SessionStart\ncommand: echo hi\n")

	out, _, err := runUserAgentTest("--only", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !strings.Contains(out, "dry-run: write "+settings) {
		t.Errorf("dry-run must name the hooks write:\n%s", out)
	}
}

func TestSyncUser_WritesThroughSymlinkedUserFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Be brief.\n")
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), "model: opus\n")
	dotfiles := filepath.Join(home, "dotfiles")
	realClaude := filepath.Join(dotfiles, "CLAUDE.md")
	realSettings := filepath.Join(dotfiles, "settings.json")
	writeFile(t, realClaude, "Mine.\n")
	writeFile(t, realSettings, "{\n  \"theme\": \"dark\"\n}\n")
	link := filepath.Join(home, ".claude", "CLAUDE.md")
	settingsLink := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realClaude, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := os.Symlink(realSettings, settingsLink); err != nil {
		t.Fatal(err)
	}

	_, warnings, err := runUserAgentTest("--only", "claude")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	for _, path := range []string{link, settingsLink} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s must stay a symlink: %v", path, err)
		}
	}
	if got := readFile(t, realClaude); !strings.Contains(got, "Mine.") || !strings.Contains(got, "Be brief.") {
		t.Errorf("the link target must get the managed block:\n%s", got)
	}
	if got := readFile(t, realSettings); !strings.Contains(got, `"model": "opus"`) || !strings.Contains(got, `"theme": "dark"`) {
		t.Errorf("the link target must get the model:\n%s", got)
	}
	if !strings.Contains(warnings, "wrote through symlink "+link) {
		t.Errorf("the write through a link must be named:\n%s", warnings)
	}
	if _, _, err := runUserAgentTest("--only", "claude", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}
}

func TestSyncUser_SettingsPassThroughTargetKeys(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "settings", "d.yaml")
	writeFile(t, spec, `model: opus
x-claude:
  model: sonnet
  alwaysThinkingEnabled: true
  statusLine:
    type: command
    command: ~/bin/status
x-codex:
  model_reasoning_summary: concise
  notify: [notify-send, done]
  profiles:
    fast:
      model: mini
`)
	claudePath := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, claudePath, "{\n  \"statusLine\": {\n    \"padding\": 1\n  }\n}\n")
	codexPath := filepath.Join(home, ".codex", "config.toml")
	writeFile(t, codexPath, "[tui]\ntheme = \"dark\"\n")

	_, warnings, err := runUserAgentTest("--only", "claude,codex")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, claudePath)), &doc); err != nil {
		t.Fatal(err)
	}
	status, _ := doc["statusLine"].(map[string]any)
	if doc["model"] != "sonnet" || doc["alwaysThinkingEnabled"] != true || status["command"] != "~/bin/status" || status["padding"] != float64(1) {
		t.Errorf("settings.json = %v", doc)
	}
	wantCodex := "model = \"opus\"\nmodel_reasoning_summary = \"concise\"\nnotify = [\"notify-send\", \"done\"]\n\n[tui]\ntheme = \"dark\"\n"
	if got := readFile(t, codexPath); got != wantCodex {
		t.Errorf("config.toml = %q, want %q", got, wantCodex)
	}
	if !strings.Contains(warnings, "x-codex.profiles") {
		t.Errorf("a table must raise a note:\n%s", warnings)
	}
	if _, _, err := runUserAgentTest("--only", "claude,codex", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}

	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "claude,codex"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, warnings)
	}
	if got := readFile(t, claudePath); got != "{\n  \"statusLine\": {\n    \"padding\": 1\n  }\n}\n" {
		t.Errorf("removal must restore settings.json:\n%s", got)
	}
	if got := readFile(t, codexPath); got != "[tui]\ntheme = \"dark\"\n" {
		t.Errorf("removal must restore config.toml:\n%s", got)
	}
}

func TestSyncUser_SettingsReachGeminiQoderCopilot(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), `model:
  gemini: gemini-3-pro
  qoder: qoder-max
  copilot: gpt-6-luna
effort:
  qoder: max
  copilot: xhigh
  gemini: high
`)
	geminiPath := filepath.Join(home, ".gemini", "settings.json")
	writeFile(t, geminiPath, "{\n  \"model\": {\n    \"maxSessionTurns\": 20\n  }\n}\n")

	_, warnings, err := runUserAgentTest("--only", "gemini,qoder,copilot")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	read := func(path string) map[string]any {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal([]byte(readFile(t, path)), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	gemini := read(geminiPath)["model"].(map[string]any)
	if gemini["name"] != "gemini-3-pro" || gemini["maxSessionTurns"] != float64(20) {
		t.Errorf("gemini model = %v", gemini)
	}
	qoder := read(filepath.Join(home, ".qoder", "settings.json"))["model"].(map[string]any)
	if qoder["name"] != "qoder-max" || qoder["reasoningEffort"] != "max" {
		t.Errorf("qoder model = %v", qoder)
	}
	copilot := read(filepath.Join(home, ".copilot", "settings.json"))
	if copilot["model"] != "gpt-6-luna" || copilot["effortLevel"] != "xhigh" {
		t.Errorf("copilot settings = %v", copilot)
	}
	if !strings.Contains(warnings, "gemini") || !strings.Contains(warnings, "effort") {
		t.Errorf("gemini effort must raise a note:\n%s", warnings)
	}
	if _, _, err := runUserAgentTest("--only", "gemini,qoder,copilot", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}
}

func TestSyncUser_ClaudeEffortNotesOlderModelsOnly(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "s.yaml"), "effort: high\n")

	_, warnings, err := runUserAgentTest("--only", "claude")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".claude", "settings.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["effortLevel"] != "high" {
		t.Errorf("effortLevel = %v, want high", doc["effortLevel"])
	}
	for _, want := range []string{"Opus 5.5, Sonnet 5.5, Haiku 5.5, Fable 5.2, and newer models", "ignored for Opus 5.5, Sonnet 5.5, Haiku 5.5, Fable 5.2, and newer models"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings miss %q:\n%s", want, warnings)
		}
	}
}

func TestSyncUser_SettingsPermissionModeLifecycle(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	settingsSpec := filepath.Join(source, "settings", "defaults.yaml")
	original := `{ "permissions": {"allow": ["Read"], "deny": ["Bash(rm:*)"], "ask": ["Write"]}, "hooks": {"Stop": []} }
`
	writeFile(t, path, original)
	for _, mode := range []string{"plan", "acceptEdits"} {
		writeFile(t, settingsSpec, "permissions:\n  default-mode: "+mode+"\n")
		if _, warnings, err := runUserAgentTest("--only", "claude,codex"); err != nil {
			t.Fatalf("sync: %v\n%s", err, warnings)
		}
		got := readFile(t, path)
		var doc map[string]any
		if err := json.Unmarshal([]byte(got), &doc); err != nil {
			t.Fatal(err)
		}
		permissions := doc["permissions"].(map[string]any)
		if permissions["defaultMode"] != mode || len(permissions) != 4 || doc["hooks"] == nil {
			t.Errorf("settings: %s", got)
		}
		if _, _, err := runUserAgentTest("--only", "claude,codex", "--check"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(settingsSpec); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "claude,codex"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("removal changed handwritten settings: %s", got)
	}
}

func TestSyncUser_SettingsPermissionModeConflictHint(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), "permissions:\n  default-mode: plan\n")
	path := filepath.Join(home, ".claude", "settings.json")
	original := `{"permissions":{"defaultMode":"default","allow":["Read"]}}`
	writeFile(t, path, original)
	_, _, err := runUserAgentTest("--only", "claude")
	if err == nil || !strings.Contains(err.Error(), `set permissions.default-mode to "default"`) {
		t.Fatalf("conflict hint: %v", err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("conflict changed settings: %s", got)
	}
	if _, _, err := runUserAgentTest("--only", "claude", "--backup"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path+".bak"); got != original {
		t.Errorf("backup changed settings: %s", got)
	}
}

func TestSyncUser_SettingsPermissionModeNotesUnsupportedFields(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), `model: opus
permissions:
  default-mode: invalid
  allow: [Read]
  deny: [Write]
  ask: [Bash]
x-claude:
  permissions:
    defaultMode: plan
`)
	_, warnings, err := runUserAgentTest("--only", "claude,codex")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	for _, want := range []string{"permissions.default-mode", "permissions.allow", "permissions.deny", "permissions.ask", "x-claude.permissions.defaultMode", "invalid", "use permissions.default-mode", "codex"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing %q: %s", want, warnings)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".claude", "settings.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"allow": []any{"Read"}, "deny": []any{"Write"}, "ask": []any{"Bash"}}
	if got := doc["permissions"]; !reflect.DeepEqual(got, want) {
		t.Errorf("only the rule lists may be written, got %v", got)
	}
}

func TestSyncUser_SettingsPermissionModeExclusionRemovesOwnedValue(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	settingsSpec := filepath.Join(source, "settings", "mode.yaml")
	original := `{"permissions":{"allow":["Read"]}}`
	writeFile(t, path, original)
	writeFile(t, settingsSpec, "permissions:\n  default-mode: plan\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.Contains(got, `"defaultMode"`) {
		t.Fatalf("mode was not written: %s", got)
	}
	writeFile(t, settingsSpec, "targets-exclude: [claude]\npermissions:\n  default-mode: bypassPermissions\n")
	if _, _, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("exclusion left owned mode or changed handwritten permissions: %s", got)
	}
}

func TestSyncUser_SettingsNoteClaudeManagedOnlyKeys(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), `x-claude:
  deniedModels: [opus]
  autoMode:
    soft_deny: [x]
`)
	_, warnings, err := runUserAgentTest("--only", "claude")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if !strings.Contains(warnings, "x-claude.deniedModels") || !strings.Contains(warnings, "managed settings only") {
		t.Errorf("warnings lack the deniedModels note:\n%s", warnings)
	}
	if strings.Contains(warnings, "autoMode") {
		t.Errorf("autoMode takes user settings, yet warnings name it:\n%s", warnings)
	}
	raw := readFile(t, filepath.Join(home, ".claude", "settings.json"))
	for _, key := range []string{`"deniedModels"`, `"autoMode"`} {
		if !strings.Contains(raw, key) {
			t.Errorf("sync must keep writing %s: %s", key, raw)
		}
	}
}

func TestSyncUser_CopilotSettingsTakeEveryDocumentedEffort(t *testing.T) {
	for _, level := range []string{"none", "minimal", "max"} {
		t.Run(level, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			writeFile(t, filepath.Join(source, "settings", "d.yaml"), "effort:\n  copilot: "+level+"\n")

			if _, warnings, err := runUserAgentTest("--only", "copilot"); err != nil {
				t.Fatalf("sync: %v\n%s", err, warnings)
			}
			var doc map[string]any
			if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".copilot", "settings.json"))), &doc); err != nil {
				t.Fatal(err)
			}
			if doc["effortLevel"] != level {
				t.Errorf("effortLevel = %v, want %s", doc["effortLevel"], level)
			}
			if _, _, err := runUserAgentTest("--only", "copilot", "--check"); err != nil {
				t.Fatalf("check after sync: %v", err)
			}
		})
	}
}

func TestSyncUser_QwenSettingsReasoningEffort(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings/defaults.yaml"), "effort: high\n")
	path := filepath.Join(home, ".qwen/settings.json")
	if _, warnings, err := runUserAgentTest("--only", "qwen"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var native struct {
		Model map[string]any `json:"model"`
	}
	if err := json.Unmarshal(got, &native); err != nil {
		t.Fatal(err)
	}
	if native.Model["reasoningEffort"] != "high" {
		t.Errorf("user Qwen effort absent: %s", got)
	}
}

func TestSyncUser_QwenEffortRemovalRestoresSettingsBytes(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".qwen/settings.json")
	const original = "{\n\t\"model\": {\"name\": \"example\",   \"temperature\": 0.3},\n\t\"theme\": \"dark\"\n}"
	writeFile(t, path, original)
	settings := filepath.Join(source, "settings/defaults.yaml")
	writeFile(t, settings, "effort: high\n")
	if _, warnings, err := runUserAgentTest("--only", "qwen"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "qwen"); err != nil {
		t.Fatalf("remove: %v\n%s", err, warnings)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("settings bytes changed after effort removal: %q", got)
	}
}

func TestSyncUser_QwenEffortRemovalDropsCreatedSettingsFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	settings := filepath.Join(source, "settings/defaults.yaml")
	writeFile(t, settings, "effort: high\n")
	if _, warnings, err := runUserAgentTest("--only", "qwen"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "qwen"); err != nil {
		t.Fatalf("remove: %v\n%s", err, warnings)
	}
	if _, err := os.Stat(filepath.Join(home, ".qwen/settings.json")); !os.IsNotExist(err) {
		t.Errorf("created settings file remains: %v", err)
	}
}

func TestImportUser_QwenReasoningEffortRoundTrips(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".qwen/settings.json")
	const original = `{"model":{"name":"example","reasoningEffort":"high","temperature":0.3}}`
	writeFile(t, path, original)
	if _, warnings, err := runImportUserTest("qwen"); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	got := readFile(t, filepath.Join(source, "settings/imported.yaml"))
	if !strings.Contains(got, "qwen: high") {
		t.Errorf("imported effort absent: %s", got)
	}
	if _, warnings, err := runUserAgentTest("--only", "qwen"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("import/sync changed existing settings: %s", got)
	}
}

func TestSyncUser_SettingsNoteClaudeGlobalConfigKeys(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "defaults.yaml"), "x-claude:\n  showNotificationPreviews: false\n")
	_, warnings, err := runUserAgentTest("--only", "claude")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if !strings.Contains(warnings, "x-claude.showNotificationPreviews") || !strings.Contains(warnings, "~/.claude.json") {
		t.Errorf("warnings lack the global-config note:\n%s", warnings)
	}
	if raw := readFile(t, filepath.Join(home, ".claude", "settings.json")); !strings.Contains(raw, `"showNotificationPreviews"`) {
		t.Errorf("sync must keep writing the key: %s", raw)
	}
}
