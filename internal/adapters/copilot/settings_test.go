package copilot

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_SettingsWritesProjectModelAndPreservesKeys(t *testing.T) {
	dir := testutil.TempCwd(t)
	path := filepath.Join(dir, defaultSettingsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"respectGitignore":true,"model":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{"model": "gpt-5.4"}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["model"] != "gpt-5.4" {
		t.Errorf("model = %#v, want gpt-5.4", got["model"])
	}
	if got["respectGitignore"] != true {
		t.Errorf("unrelated key lost: %#v", got)
	}
}

func TestEmit_NoSettingsFileWithoutPortableModel(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(nil), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, defaultSettingsFile)); !os.IsNotExist(err) {
		t.Errorf("settings file should not be written without a model: %v", err)
	}
}

// docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference,
// under "Repository settings (`.github/copilot/settings.json`)":
// "`disabledMcpServers` | `string[]` | Union—repository can add
// entries, never remove | MCP servers configured but not started."
// A `disabled: true` MCP spec used to start anyway under Copilot CLI
// while the coverage note claimed no file-based route existed (#888).
func TestEmit_SettingsWritesDisabledMcpServers(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "zeta", Meta: map[string]any{"command": "npx", "disabled": true}},
		{Kind: spec.KindMCP, Name: "alpha", Meta: map[string]any{"command": "npx", "disabled": true}},
		{Kind: spec.KindMCP, Name: "live", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, defaultSettingsFile))), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got[disabledMcpServersKey], []any{"alpha", "zeta"}) {
		t.Errorf("%s = %#v, want the two disabled names sorted", disabledMcpServersKey, got[disabledMcpServersKey])
	}
}

// The list rides the same MergeJSONFile as `model`, so the two land
// together and nothing else in the file is touched.
func TestEmit_SettingsMergesModelAndDisabledTogether(t *testing.T) {
	dir := testutil.TempCwd(t)
	path := filepath.Join(dir, defaultSettingsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"respectGitignore":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{"model": "gpt-5.4"}},
		{Kind: spec.KindMCP, Name: "alpha", Meta: map[string]any{"command": "npx", "disabled": true}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, path)), &got); err != nil {
		t.Fatal(err)
	}
	if got["model"] != "gpt-5.4" || got["respectGitignore"] != true || got[disabledMcpServersKey] == nil {
		t.Errorf("settings merge dropped something: %#v", got)
	}
}

// No disabled server and no model means no settings file at all.
func TestEmit_SettingsStaysUnwrittenWithoutDisabledOrModel(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "live", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, defaultSettingsFile)); !os.IsNotExist(err) {
		t.Errorf("settings file written with nothing to say: %v", err)
	}
}

// The MCP files themselves still carry no `disabled` key: no schema
// here has one. The coverage note now names the VS Code reader only,
// since the CLI half is covered by disabledMcpServers above.
func TestEmit_MCPFilesStillCarryNoDisabledKey(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "alpha", Meta: map[string]any{"command": "npx", "disabled": true}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".vscode/mcp.json", ".github/mcp.json"} {
		if got := adaptertest.ReadFile(t, filepath.Join(dir, rel)); strings.Contains(got, "disabled") {
			t.Errorf("%s must carry no disabled key, got:\n%s", rel, got)
		}
	}
}

// docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers:
// "Next to Tools, specify which tools from the server should be
// available. Enter `*` to include all tools, or provide a
// comma-separated list of tool names (no quotes needed). The default
// is `*`." The same page's configuration-file example carries
// `"tools": ["*"]` on both the local and the http server (#888).
func TestEmit_MCPToolsAllowlistOnCopilotCLIFiles(t *testing.T) {
	dir := testutil.TempCwd(t)
	cfg := &config.Config{Outputs: map[string]config.Output{
		"copilot": {RootMCPFile: ".mcp.json"},
	}}
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "gh", Meta: map[string]any{
			"command": "npx",
			"tools":   []any{"list_issues", "create_issue"},
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".github/mcp.json", ".mcp.json"} {
		got := adaptertest.ReadFile(t, filepath.Join(dir, rel))
		if !strings.Contains(got, "list_issues") || !strings.Contains(got, "create_issue") {
			t.Errorf("%s lost the tools allowlist:\n%s", rel, got)
		}
	}
	// VS Code's own MCP reference documents no per-server `tools` key,
	// and `.vscode/mcp.json` is its file.
	if got := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json")); strings.Contains(got, "list_issues") {
		t.Errorf("tools must not reach the VS Code file:\n%s", got)
	}
}

// The command-hook field table: "`cwd` | string | No | Working
// directory for the command (relative to repository root or
// absolute)." and "`env` | object | No | Environment variables to set
// (supports variable expansion)." Neither had any route into the
// emitted JSON before #888, and the file is wholly managed, so a hand
// edit was wiped on the next sync.
func TestEmit_HookCarriesCwdAndEnv(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "build", Meta: map[string]any{
			"event":   "PostToolUse",
			"command": "make build",
			"cwd":     "packages/web",
			"env":     map[string]any{"CI": "1", "NODE_ENV": "test"},
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/hooks/agnostic-ai.json"))
	for _, want := range []string{`"cwd": "packages/web"`, `"NODE_ENV": "test"`, `"CI": "1"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// `x-copilot.cwd` and `x-copilot.env` reach the same fields, so a
// cross-target hook spec can keep them out of every other target's
// frontmatter.
func TestEmit_HookCwdAndEnvFromXCopilot(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "build", Meta: map[string]any{
			"event":   "PostToolUse",
			"command": "make build",
			"x-copilot": map[string]any{
				"cwd": "packages/api",
				"env": map[string]any{"TOKEN": "x"},
			},
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/hooks/agnostic-ai.json"))
	for _, want := range []string{`"cwd": "packages/api"`, `"TOKEN": "x"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// A hook that sets neither gains no `cwd` key, and its `env` holds only
// the target variable every command hook carries.
func TestEmit_HookWithoutCwdOrEnvWritesOnlyTheTargetEnv(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "fmt", Meta: map[string]any{
			"event": "PostToolUse", "command": "gofmt -w",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/hooks/agnostic-ai.json"))
	if strings.Contains(got, `"cwd"`) || strings.Count(got, `": "`) != 3 || !strings.Contains(got, `"AGNOSTIC_AI_TARGET": "copilot"`) {
		t.Errorf("unset fields must stay out of the file:\n%s", got)
	}
}

// TestEmit_SettingsNotesPermissionsAreMDMOnly covers the gap #917
// filed: a portable permission policy reached nothing here and said
// nothing either, so a user's allow and deny lists vanished in silence.
//
// Copilot's repository-settings table is closed and names no
// `permissions` key. Its deny/ask/allow grammar exists, but only in
// device-level MDM managed settings, which no project-tier tool can
// write. The note has to say that rather than imply the vendor has no
// such feature at all.
func TestEmit_SettingsNotesPermissionsAreMDMOnly(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()

	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Read(**)"},
			"deny":  []any{"Bash(rm:*)"},
		}}},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()

	note := buf.String()
	for _, want := range []string{"`permissions`", "copilot", "MDM"} {
		if !strings.Contains(note, want) {
			t.Errorf("expected coverage note to mention %q, got: %s", want, note)
		}
	}
	// A permissions-only spec must not create the settings file: there
	// is no key to put the policy under.
	if _, err := os.Stat(filepath.Join(".github", "copilot", "settings.json")); err == nil {
		t.Error("a permissions-only settings spec wrote a settings file")
	}
}

// An `x-copilot` key on a settings spec reaches the repository
// settings file untouched, and leaves `model` alone. Copilot's
// repository table carries keys this project does not model, such as
// `respectGitignore`, and the hatch is how an author reaches them
// without hand-editing a generated file (#949).
func TestEmit_SettingsCustomTargetKeysReachTheFile(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{
		"model":     "gpt-5.4",
		"x-copilot": map[string]any{"respectGitignore": false},
	}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, defaultSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["respectGitignore"] != false {
		t.Errorf("x-copilot.respectGitignore never reached the file: %#v", got)
	}
	if got["model"] != "gpt-5.4" {
		t.Errorf("model = %#v, want the managed key untouched", got["model"])
	}
	if _, hasX := got["x-copilot"]; hasX {
		t.Errorf("the x-copilot wrapper must not be written: %#v", got)
	}
}

// An `x-copilot.disabledMcpServers` entry joins the names the MCP
// specs contributed instead of replacing them, which is also how the
// vendor merges that key: "Union, repository can add entries, never
// remove" (#966).
func TestEmit_SettingsCustomDisabledServersJoinTheManagedOnes(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "github", Meta: map[string]any{
			"command": "gh-mcp", "disabled": true,
		}},
		{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{
			"x-copilot": map[string]any{"disabledMcpServers": []any{"author-only"}},
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, defaultSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := []any{"github", "author-only"}
	if !reflect.DeepEqual(got["disabledMcpServers"], want) {
		t.Errorf("disabledMcpServers = %#v, want %#v", got["disabledMcpServers"], want)
	}
}

func TestEmit_SettingsWritesRepositoryEffortLevel(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{"effort": "high"}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, defaultSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["effortLevel"] != "high" {
		t.Errorf("effortLevel = %#v, want high", got["effortLevel"])
	}
}

func TestEmit_SettingsWritesEveryDocumentedEffortLevel(t *testing.T) {
	for _, level := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		t.Run(level, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{"effort": level}}}
			if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, defaultSettingsFile))
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if got["effortLevel"] != level {
				t.Errorf("effortLevel = %#v, want %s", got["effortLevel"], level)
			}
		})
	}
}

func TestEmit_SettingsDropsUndocumentedEffortLevel(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{"effort": "ultra"}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, defaultSettingsFile)); err == nil {
		t.Error("an undocumented effort must not reach the settings file")
	}
}

func TestAgentEffortLevels_KeepsTheFourValuesCopilotLists(t *testing.T) {
	agents := []spec.Entry{
		{Kind: spec.KindAgent, Name: "a", Meta: map[string]any{"effort": "xhigh"}},
		{Kind: spec.KindAgent, Name: "b", Meta: map[string]any{"effort": "none"}},
		{Kind: spec.KindAgent, Name: "c", Meta: map[string]any{"effort": "max"}},
	}
	got := Adapter{}.AgentEffortLevels(agents)
	if !reflect.DeepEqual(got, map[string]string{"a": "xhigh"}) {
		t.Errorf("agent efforts = %#v, want only a: xhigh", got)
	}
}

func emitCwdHook(t *testing.T, meta map[string]any) map[string]any {
	t.Helper()
	dir := testutil.TempCwd(t)
	meta["event"] = "PreToolUse"
	entries := []spec.Entry{{Kind: spec.KindHook, Name: "guard", Meta: meta}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, ".github/hooks/agnostic-ai.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Hooks["PreToolUse"][0]
}

func TestEmit_HookCwdMakesScriptPathRelativeToCwd(t *testing.T) {
	for name, tc := range map[string]struct {
		meta map[string]any
		key  string
		want string
	}{
		"command":        {map[string]any{"command": ".agnostic-ai/hooks/guard.sh", "cwd": "sub"}, "command", "../.agnostic-ai/hooks/guard.sh"},
		"nested cwd":     {map[string]any{"command": ".github/hooks/scripts/guard.sh --x", "cwd": "a/b"}, "command", "../../.github/hooks/scripts/guard.sh --x"},
		"inside cwd":     {map[string]any{"command": ".github/hooks/scripts/guard.sh", "cwd": ".github/hooks"}, "command", "./scripts/guard.sh"},
		"interpreter":    {map[string]any{"command": "bash .github/hooks/scripts/guard.sh", "cwd": "sub"}, "command", "bash ../.github/hooks/scripts/guard.sh"},
		"unset cwd":      {map[string]any{"command": ".agnostic-ai/hooks/guard.sh"}, "command", ".agnostic-ai/hooks/guard.sh"},
		"absolute cwd":   {map[string]any{"command": "scripts/guard.sh", "cwd": "/srv/app"}, "command", "scripts/guard.sh"},
		"escaping cwd":   {map[string]any{"command": "scripts/guard.sh", "cwd": "../x"}, "command", "scripts/guard.sh"},
		"absolute path":  {map[string]any{"command": "/usr/bin/guard", "cwd": "sub"}, "command", "/usr/bin/guard"},
		"variable path":  {map[string]any{"command": "$HOME/guard.sh", "cwd": "sub"}, "command", "$HOME/guard.sh"},
		"not a path":     {map[string]any{"command": "make build", "cwd": "sub"}, "command", "make build"},
		"exec path":      {map[string]any{"command": ".agnostic-ai/hooks/guard", "args": []any{"--strict"}, "cwd": "sub"}, "exec", "../.agnostic-ai/hooks/guard"},
		"exec first arg": {map[string]any{"command": "node", "args": []any{".agnostic-ai/hooks/guard.js", "--strict"}, "cwd": "sub"}, "exec", "node"},
		"user argument":  {map[string]any{"command": "rm artifacts/state.json", "cwd": "sub"}, "command", "rm artifacts/state.json"},
		"user script":    {map[string]any{"command": "./scripts/guard", "cwd": "sub"}, "command", "./scripts/guard"},
		"drive path":     {map[string]any{"command": "C:/Tools/guard.exe", "cwd": "sub"}, "command", "C:/Tools/guard.exe"},
		"drive exec":     {map[string]any{"command": "C:/Tools/guard.exe", "args": []any{"x"}, "cwd": "sub"}, "exec", "C:/Tools/guard.exe"},
		"UNC path":       {map[string]any{"command": `\\srv\share\guard.exe`, "cwd": "sub"}, "command", `\\srv\share\guard.exe`},
	} {
		t.Run(name, func(t *testing.T) {
			got := emitCwdHook(t, tc.meta)
			if got[tc.key] != tc.want {
				t.Errorf("%s = %q, want %q (%v)", tc.key, got[tc.key], tc.want, got)
			}
		})
	}
	got := emitCwdHook(t, map[string]any{"command": "node", "args": []any{".agnostic-ai/hooks/guard.js", "--strict"}, "cwd": "sub"})
	if args, _ := got["args"].([]any); len(args) != 2 || args[0] != "../.agnostic-ai/hooks/guard.js" || args[1] != "--strict" {
		t.Errorf("args = %v", got["args"])
	}
}
