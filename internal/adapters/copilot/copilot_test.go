package copilot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Rule with globs frontmatter must emit a separate per-file
// instructions file with applyTo derived from the globs.
func TestEmit_RuleWithGlobs_WritesScopedInstruction(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindRule,
			Name: "ts-style",
			Meta: map[string]any{"globs": "src/**/*.ts,**/*.tsx"},
			Body: "Prefer named exports.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/instructions/ts-style.instructions.md"))
	for _, want := range []string{
		"applyTo: \"src/**/*.ts,**/*.tsx\"",
		"Prefer named exports.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, ".github/copilot-instructions.md")); !os.IsNotExist(err) {
		t.Errorf("expected no main file when only scoped rules exist, err=%v", err)
	}
}

// An always-on rule (alwaysApply: true, or no globs/scope) emits a
// catch-all (applyTo: "**") per-file instruction by default, the same
// shape agents and skills use, so it reaches Copilot without an opt-in.
// The adapter still leaves .github/copilot-instructions.md to `sync`.
// The legacy concatenated layout (outputs.copilot.rules-file) is the one
// case that suppresses the per-file emission (see TestEmit_LegacyRulesFile_*).
func TestEmit_RuleAlwaysOn_WritesCatchAllInstruction(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindRule,
			Name: "conventional-commits",
			Meta: map[string]any{"alwaysApply": true},
			Body: "Use Conventional Commits.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, ".github/copilot-instructions.md")); !os.IsNotExist(err) {
		t.Errorf("adapter should not write .github/copilot-instructions.md by default; sync owns the entry-point, err=%v", err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/instructions/conventional-commits.instructions.md"))
	for _, want := range []string{"applyTo: \"**\"", "Use Conventional Commits."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in always-on rule instruction:\n%s", want, got)
		}
	}
}

func TestEmit_LegacyRulesFile_WritesAlwaysOnRules(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{"copilot": {RulesFile: ".github/copilot-instructions.md"}},
	}
	entries := []spec.Entry{
		{
			Kind: spec.KindRule,
			Name: "conventional-commits",
			Meta: map[string]any{"alwaysApply": true},
			Body: "Use Conventional Commits.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/copilot-instructions.md"))
	if !strings.Contains(got, "Use Conventional Commits.") {
		t.Errorf("legacy rules-file should contain always-on rule body:\n%s", got)
	}
}

// Agents emit natively as custom agent profiles under .github/agents/,
// not as flattened catch-all instructions.
func TestEmit_Agent_WritesNativeAgentProfile(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindAgent,
			Name: "pr-reviewer",
			Meta: map[string]any{"description": "Review PRs like an owner."},
			Body: "Open the PR. Read it. Comment.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/agents/pr-reviewer.agent.md"))
	for _, want := range []string{
		"name: pr-reviewer",
		"description: Review PRs like an owner.",
		"Open the PR. Read it. Comment.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".github/instructions/agent-pr-reviewer.instructions.md")); !os.IsNotExist(err) {
		t.Errorf("agents must not emit as flattened instructions anymore, err=%v", err)
	}
}

// x-copilot.{tools,model} pass through into the agent profile frontmatter.
func TestEmit_Agent_ToolsAndModelPassThrough(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindAgent,
			Name: "researcher",
			Meta: map[string]any{
				"description": "Research things.",
				"x-copilot": map[string]any{
					"tools": []any{"read", "search"},
					"model": "gpt-5",
				},
			},
			Body: "body",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/agents/researcher.agent.md"))
	for _, want := range []string{"tools:", "- read", "- search", "model: gpt-5"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

// Skills emit natively as one folder per skill under .github/skills/,
// not as flattened catch-all instructions.
func TestEmit_Skill_WritesNativeSkillFolder(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindSkill,
			Name: "yaml-validator",
			Path: "skills/yaml-validator.md",
			Meta: map[string]any{"description": "Validate YAML."},
			Body: "Validate YAML with the schema.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/skills/yaml-validator/SKILL.md"))
	for _, want := range []string{"name: yaml-validator", "description: Validate YAML.", "Validate YAML with the schema."} {
		if !strings.Contains(got, want) {
			t.Errorf("SKILL.md missing %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".github/instructions/skill-yaml-validator.instructions.md")); !os.IsNotExist(err) {
		t.Errorf("skills must not emit as flattened instructions anymore, err=%v", err)
	}
}

// A custom key under x-copilot reaches the SKILL.md frontmatter while
// shared top-level keys stay stripped. See #367.
func TestEmit_Skill_CustomXCopilotKeyReachesFrontmatter(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindSkill,
			Name: "yaml-validator",
			Path: "skills/yaml-validator.md",
			Meta: map[string]any{
				"globs":     "src/**",
				"x-copilot": map[string]any{"some-copilot-key": "manual"},
			},
			Body: "Validate YAML with the schema.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/skills/yaml-validator/SKILL.md"))
	if !strings.Contains(got, "some-copilot-key: manual") {
		t.Errorf("missing custom x-copilot key in %s", got)
	}
	if strings.Contains(got, "globs:") {
		t.Errorf("shared top-level key leaked into %s", got)
	}
}

// A rule with no globs but a scope from source layout derives applyTo
// from the scope (so rules/backend/*.md auto-target backend/**).
func TestEmit_RuleWithScope_DerivesApplyToFromScope(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind:  spec.KindRule,
			Name:  "auth-style",
			Scope: "backend",
			Body:  "Validate inputs at the boundary.",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".github/instructions/auth-style.instructions.md"))
	if !strings.Contains(got, "applyTo: \"backend/**\"") {
		t.Errorf("expected scope-derived applyTo, got: %s", got)
	}
}

// outputs.copilot.instructions-dir overrides the default directory.
func TestEmit_InstructionsDirOverride(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{
			"copilot": {InstructionsDir: "custom/instructions"},
		},
	}
	entries := []spec.Entry{
		{
			Kind: spec.KindRule,
			Name: "r1",
			Meta: map[string]any{"globs": "src/**"},
			Body: "rule body",
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "custom/instructions/r1.instructions.md")); err != nil {
		t.Errorf("expected override path written: %v", err)
	}
}

// MCP emission is unchanged: VS Code schema at .vscode/mcp.json.
func TestEmit_MCPFile_Unchanged(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y"},
			},
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json"))
	for _, want := range []string{`"servers"`, `"type": "stdio"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestEmit_MCPFile_VSCodeExtras(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command":        "node",
				"cwd":            "${workspaceFolder}",
				"envFile":        "${workspaceFolder}/.env",
				"sandboxEnabled": true,
				"dev":            map[string]any{"watch": "src/**/*.ts", "debug": map[string]any{"type": "node"}},
			},
		},
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{
				"type":  "http",
				"url":   "https://example.test/mcp",
				"oauth": map[string]any{"clientId": "example-client-id"},
			},
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	vscode := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json"))
	for _, want := range []string{
		`"cwd": "${workspaceFolder}"`,
		`"envFile": "${workspaceFolder}/.env"`,
		`"sandboxEnabled": true`,
		`"type": "node"`,
		`"clientId": "example-client-id"`,
	} {
		if !strings.Contains(vscode, want) {
			t.Errorf("missing %q in %s", want, vscode)
		}
	}

	cli := adaptertest.ReadFile(t, filepath.Join(dir, ".github/mcp.json"))
	if !strings.Contains(cli, `"cwd": "${workspaceFolder}"`) {
		t.Errorf("missing cwd in %s", cli)
	}
	for _, absent := range []string{"envFile", "sandboxEnabled", "clientId", "\"dev\""} {
		if strings.Contains(cli, absent) {
			t.Errorf("Copilot CLI's mcpServers schema must not carry VS Code extra %q: %s", absent, cli)
		}
	}
}

func TestEmit_MCPFile_VSCodeExtrasFromXCopilot(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "box",
			Meta: map[string]any{
				"type":    "stdio",
				"command": "node",
				"x-copilot": map[string]any{
					"cwd":            "${workspaceFolder}/app",
					"sandboxEnabled": true,
					"sandbox":        map[string]any{"filesystem": map[string]any{"allowWrite": []any{"${workspaceFolder}/out"}}},
				},
			},
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{Outputs: map[string]config.Output{"copilot": {RootMCPFile: ".mcp.json"}}}, false); err != nil {
		t.Fatal(err)
	}

	vscode := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json"))
	for _, want := range []string{`"cwd": "${workspaceFolder}/app"`, `"sandboxEnabled": true`, `"allowWrite"`} {
		if !strings.Contains(vscode, want) {
			t.Errorf("missing %q in %s", want, vscode)
		}
	}
	for _, path := range []string{".github/mcp.json", ".mcp.json"} {
		cli := adaptertest.ReadFile(t, filepath.Join(dir, path))
		if !strings.Contains(cli, `"cwd": "${workspaceFolder}/app"`) {
			t.Errorf("missing cwd in %s: %s", path, cli)
		}
		for _, absent := range []string{"sandbox", "allowWrite", "x-copilot"} {
			if strings.Contains(cli, absent) {
				t.Errorf("%s must not carry %q: %s", path, absent, cli)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".github/mcp.json")); err != nil {
		t.Errorf(".github/mcp.json not written: %v", err)
	}
}

// `.vscode/mcp.json` alone reaches no Copilot CLI user: "The
// `.vscode/mcp.json` file for VS Code is not read by Copilot CLI. It
// uses the unsupported top-level key `servers`." The CLI's own
// project-level discovery table names `.github/mcp.json` as "Shared
// configuration that is committed to the repository", and that file
// takes the `mcpServers` wrapper (#646).
func TestEmit_MCP_WritesGitHubCLIFileWithMcpServersWrapper(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{"command": "npx", "args": []any{"-y"}},
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}

	cli := adaptertest.ReadFile(t, filepath.Join(dir, ".github/mcp.json"))
	if !strings.Contains(cli, `"mcpServers"`) {
		t.Errorf("expected the mcpServers wrapper Copilot CLI accepts: %s", cli)
	}
	if strings.Contains(cli, `"servers"`) {
		t.Errorf("the CLI calls the servers key unsupported: %s", cli)
	}
	if !strings.Contains(cli, `"command": "npx"`) {
		t.Errorf("missing the server itself: %s", cli)
	}

	// The VS Code file keeps its own wrapper; both readers stay served.
	vscode := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json"))
	if !strings.Contains(vscode, `"servers"`) {
		t.Errorf("VS Code file must keep the servers wrapper: %s", vscode)
	}
}

func TestEmit_MCP_CLIFileOverride(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{
			"copilot": {CLIMCPFile: "vendor/copilot-mcp.json"},
		},
	}
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vendor/copilot-mcp.json")); err != nil {
		t.Errorf("expected override path written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github/mcp.json")); !os.IsNotExist(err) {
		t.Errorf("expected no output at the default CLI path, err=%v", err)
	}
}

// An empty bundle produces no files at all - no stub main file, no MCP file.
func TestEmit_EmptyBundle_WritesNothing(t *testing.T) {
	dir := testutil.TempCwd(t)

	if err := New().Emit(emit.NewSession(), spec.NewBundle(nil), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github/copilot-instructions.md")); !os.IsNotExist(err) {
		t.Errorf("expected no main file for empty bundle, err=%v", err)
	}
	for _, mcpFile := range []string{".vscode/mcp.json", ".github/mcp.json"} {
		if _, err := os.Stat(filepath.Join(dir, mcpFile)); !os.IsNotExist(err) {
			t.Errorf("expected no %s for empty bundle, err=%v", mcpFile, err)
		}
	}
}

func TestEmit_ChatmodesDirEmitsAgentAsChatmode(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	cfg := &config.Config{
		Outputs: map[string]config.Output{
			target: {ChatmodesDir: ".github/chatmodes"},
		},
	}
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "researcher", Meta: map[string]any{
			"description": "deep research",
			"model":       "sonnet",
			"tools":       []any{"Read", "Grep", "Bash"},
		}, Body: "You are a researcher.\n"},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".github/chatmodes/researcher.chatmode.md"))
	if err != nil {
		t.Fatalf("expected chatmode file: %v", err)
	}
	for _, want := range []string{"description: deep research", "model: sonnet", "tools: [Read, Grep, Bash]", "You are a researcher."} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in chatmode body:\n%s", want, got)
		}
	}
	// The native agent profile still emits alongside the chat mode.
	if _, err := os.Stat(filepath.Join(dir, ".github/agents/researcher.agent.md")); err != nil {
		t.Errorf("agent profile must remain when chatmodes-dir is set: %v", err)
	}
}

func TestEmit_NoChatmodesDirSkipsEmission(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "x", Meta: map[string]any{}, Body: "x"},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github/chatmodes/x.chatmode.md")); err == nil {
		t.Error("chatmodes dir not configured; should not emit chatmode file")
	}
}

// Copilot harness sessions do not read .vscode/mcp.json; they read a workspace-root
// .mcp.json natively (code.visualstudio.com/docs/agent-customization/mcp-servers).
// The root copy is opt-in so a project that does not need it gets no
// surprise file at its root.
func TestEmit_RootMCPFile_IsOptIn(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx", "args": []any{"-y", "server"}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); !os.IsNotExist(err) {
		t.Errorf("root .mcp.json must not be written unless opted in, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".vscode/mcp.json")); err != nil {
		t.Errorf(".vscode/mcp.json is still the default: %v", err)
	}
}

func TestEmit_RootMCPFile_UsesMCPServersWrapper(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{"copilot": {RootMCPFile: ".mcp.json"}},
	}
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx", "args": []any{"-y", "server"}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	root := adaptertest.ReadFile(t, filepath.Join(dir, ".mcp.json"))
	// The reader of the root file calls `servers` unsupported, so the two
	// files cannot share one wrapper. See the emitMCP doc comment.
	if !strings.Contains(root, `"mcpServers"`) {
		t.Errorf("root .mcp.json must use the mcpServers wrapper:\n%s", root)
	}
	if strings.Contains(root, `"servers"`) {
		t.Errorf("root .mcp.json must not use the unsupported servers wrapper:\n%s", root)
	}
	if !strings.Contains(root, `"fs"`) {
		t.Errorf("root .mcp.json missing the server entry:\n%s", root)
	}
	vscode := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json"))
	if !strings.Contains(vscode, `"servers"`) {
		t.Errorf(".vscode/mcp.json must keep the VS Code servers wrapper:\n%s", vscode)
	}
	if strings.Contains(vscode, `"mcpServers"`) {
		t.Errorf(".vscode/mcp.json must not use the mcpServers wrapper:\n%s", vscode)
	}
}

func TestEmit_RootMCPFile_SkippedWhenNoServers(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{"copilot": {RootMCPFile: ".mcp.json"}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(nil), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); !os.IsNotExist(err) {
		t.Errorf("no MCP specs means no root file, err=%v", err)
	}
}

func TestEmit_EmptyToolsListDisablesTools(t *testing.T) {
	for name, cfg := range map[string]*config.Config{
		"agent":    {},
		"chatmode": {Outputs: map[string]config.Output{target: {ChatmodesDir: ".github/chatmodes"}}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			entries := []spec.Entry{{Kind: spec.KindAgent, Name: "quiet", Meta: map[string]any{
				"description": "No tools.",
				"x-copilot":   map[string]any{"tools": []any{}},
			}, Body: "body"}}
			if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
				t.Fatal(err)
			}
			path := ".github/agents/quiet.agent.md"
			if name == "chatmode" {
				path = ".github/chatmodes/quiet.chatmode.md"
			}
			if got := adaptertest.ReadFile(t, filepath.Join(dir, path)); !strings.Contains(got, "tools: []") {
				t.Errorf("missing empty tools list in %s", got)
			}
		})
	}
}

func TestEmit_NativeMCPClientSettingsKeepEditorShape(t *testing.T) {
	dir := testutil.TempCwd(t)
	cfg := &config.Config{Outputs: map[string]config.Output{"copilot": {RootMCPFile: ".mcp.json"}}}
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "http", "url": "https://example.invalid/mcp", "oauthClientId": "shared-client", "x-copilot": map[string]any{"oauthClientId": "native-client", "timeout": 45000, "oauth": map[string]any{"clientId": "editor-client"}}}},
		{Kind: spec.KindMCP, Name: "local", Meta: map[string]any{"command": "server", "cwd": "/tmp", "timeout": 45000}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{".github/mcp.json", ".mcp.json"} {
		got := adaptertest.ReadFile(t, filepath.Join(dir, path))
		for _, want := range []string{`"oauthClientId": "native-client"`, `"cwd": "/tmp"`, `"timeout": 45000`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s missing %s: %s", path, want, got)
			}
		}
		if strings.Contains(got, "editor-client") || strings.Contains(got, "shared-client") {
			t.Errorf("wrong native shape: %s", got)
		}
	}
	editor := adaptertest.ReadFile(t, filepath.Join(dir, ".vscode/mcp.json"))
	if !strings.Contains(editor, `"clientId": "editor-client"`) || strings.Contains(editor, "oauthClientId") || strings.Contains(editor, `"timeout":`) {
		t.Errorf("legacy editor shape changed: %s", editor)
	}
}

func TestEmit_MCPInvalidOptionNoteIsSharedByCLIOutputs(t *testing.T) {
	dir := testutil.TempCwd(t)
	var warnings strings.Builder
	notes := emit.NewNotes(&warnings)
	cfg := &config.Config{
		OnUnsupported: "silent",
		Outputs:       map[string]config.Output{"copilot": {RootMCPFile: ".mcp.json"}},
	}
	entries := []spec.Entry{{
		Kind: spec.KindMCP,
		Name: "srv",
		Meta: map[string]any{"command": "server", "deferTools": "sometimes"},
	}}
	adapter := New()
	if err := adapter.Emit(emit.NewSession(notes), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{".github/mcp.json", ".mcp.json", ".vscode/mcp.json"} {
		if got := adaptertest.ReadFile(t, filepath.Join(dir, path)); strings.Contains(got, `"deferTools"`) {
			t.Errorf("%s includes the rejected option: %s", path, got)
		}
	}
	const want = `copilot: MCP "srv" deferTools "sometimes" must be one of auto, never`
	notes.FlushCoverageNotes()
	if got := warnings.String(); strings.Count(got, want) != 1 || strings.Count(got, "\n") != 1 {
		t.Errorf("want one project note containing %q, got %q", want, got)
	}

	warnings.Reset()
	servers := adapter.UserMCPServers(entries, notes)
	server, ok := servers["srv"].(map[string]any)
	if !ok || server["deferTools"] != nil || server["command"] != "server" {
		t.Errorf("unexpected user server: %v", servers)
	}
	notes.FlushCoverageNotes()
	if got := warnings.String(); strings.Count(got, want) != 1 || strings.Count(got, "\n") != 1 {
		t.Errorf("want one user note containing %q, got %q", want, got)
	}
}

func TestEmit_SkillPreapprovesOnlyEquivalentTools(t *testing.T) {
	dir := testutil.TempCwd(t)
	notes := adaptertest.SwapNoteWarner(t)
	skills := []spec.Entry{
		{Kind: spec.KindSkill, Name: "review", Meta: map[string]any{"allowed-tools": "Read, Grep, Bash(git diff *), Edit"}},
		{Kind: spec.KindSkill, Name: "scoped", Meta: map[string]any{"allowed-tools": []any{"Read(src/**)"}}},
		{Kind: spec.KindSkill, Name: "disabled", Meta: map[string]any{"allowed-tools": "Bash", "x-copilot": map[string]any{"allowed-tools": nil}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(skills), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	for _, skill := range skills {
		body := adaptertest.ReadFile(t, filepath.Join(dir, defaultSkillsDir, skill.Name, "SKILL.md"))
		rendered, err := spec.ParseMarkdownBytes(spec.KindSkill, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		tools, set := rendered.Meta["allowed-tools"]
		if skill.Name == "review" {
			if got := strings.Join(emit.StringSlice(tools), ","); got != "view,grep" {
				t.Errorf("pre-approved tools = %q, want view,grep", got)
			}
		} else if set {
			t.Errorf("%s pre-approved %v", skill.Name, tools)
		}
	}
	emit.FlushCoverageNotes()
	for _, value := range []string{"Bash(git diff *)", "Edit", "Read(src/**)"} {
		if !strings.Contains(notes.String(), value) {
			t.Errorf("missing skipped tool %q in %s", value, notes)
		}
	}
}
