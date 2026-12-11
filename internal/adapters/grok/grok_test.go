package grok

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func kitSinkBundle() spec.Bundle {
	return spec.NewBundle([]spec.Entry{
		{Kind: spec.KindRule, Name: "style", Body: "Keep functions short."},
		{Kind: spec.KindRule, Name: "database", Scope: "backend", Body: "Use transactions."},
		{Kind: spec.KindAgent, Name: "reviewer", Meta: map[string]any{"description": "Review changes", "can": []any{"read"}, "effort": "high", "maxTurns": 8, "background": true}, Body: "Find defects."},
		{Kind: spec.KindSkill, Name: "review", Meta: map[string]any{"description": "Review work", "disable-model-invocation": true}, Body: "Read the diff."},
		{Kind: spec.KindCommand, Name: "check", Meta: map[string]any{"description": "Check work"}, Body: "Check $ARGUMENTS."},
		{Kind: spec.KindMCP, Name: "local", Meta: map[string]any{"command": "server", "args": []any{"--stdio"}, "cwd": "backend", "disabled": true}},
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "sse", "url": "https://example.com/sse", "headers": map[string]any{"Authorization": "${TOKEN}"}, "startup_timeout_sec": 30, "tool_timeout_sec": 90, "x-grok": map[string]any{"headers_helper": "sh headers.sh"}}},
		{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "echo ok 'a b'", "timeout": 7}},
		{Kind: spec.KindHook, Name: "http-hook", Meta: map[string]any{
			"event": "PostToolUse", "x-grok": map[string]any{"hooks": map[string]any{
				"PostToolUse": []any{map[string]any{"hooks": []any{map[string]any{
					"type": "http", "url": "https://audit.invalid/hook", "timeout": 30,
				}}}},
			}},
		}},
		{Kind: spec.KindSettings, Name: "permissions", Meta: map[string]any{
			"permissions": map[string]any{"deny": []any{"Bash(git push *)"}},
			"x-grok": map[string]any{"permission": map[string]any{"rules": []any{
				map[string]any{"action": "deny", "tool": "bash", "pattern": "echo audit-proof"},
			}}},
		}},
	})
}
func visibleConfig() *config.Config {
	return &config.Config{Gitignore: config.Gitignore{Enabled: true, Commit: []string{"grok:instructions"}}}
}

func TestKitSink_HooksPreserveArgumentsOnWindows(t *testing.T) {
	for _, hook := range kitSinkBundle().Hooks {
		for _, command := range emit.HookCommands(hook.Meta["command"]) {
			if !emit.PowerShellReadsFold(command, emit.HookArgs(target, hook.Meta)) {
				t.Errorf("shared hook %s has arguments Windows cannot preserve", hook.Name)
			}
		}
	}
}

func TestWindowsScriptRewrite_RequiresNativeQuoting(t *testing.T) {
	for _, tc := range []struct {
		name, command, dir string
		reject             bool
	}{
		{"short name", ".agnostic-ai/scripts/guard.ps1", "C:/Users/RUNNER~1/hooks", false},
		{"spaces", ".agnostic-ai/scripts/guard.ps1", "C:/User Hooks", true},
		{"explicit invocation", `& ".agnostic-ai/scripts/guard.ps1"`, "C:/User Hooks", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := emit.RewriteUserHookPath(tc.command, "grok", tc.dir)
			err := ValidateWindowsScriptRewrite(tc.command, after, tc.dir)
			if (err != nil) != tc.reject {
				t.Errorf("rewrite %q: rejection = %v, want %v", after, err, tc.reject)
			}
			if err != nil && !strings.Contains(err.Error(), "native wrapper") {
				t.Errorf("missing native correction: %v", err)
			}
		})
	}
}

func TestHookFile_RejectsInvalidNativeHTTPURL(t *testing.T) {
	for name, tc := range map[string]struct{ address, want string }{
		"missing":        {"", "HTTP or HTTPS url"},
		"invalid scheme": {"file:///local", "HTTP or HTTPS url"},
		"credential":     {"https://audit.invalid/hook?token=credential-fixture", "literal credential"},
	} {
		t.Run(name, func(t *testing.T) {
			entry := spec.Entry{Kind: spec.KindHook, Name: "webhook", Meta: map[string]any{
				"x-grok": map[string]any{"hooks": map[string]any{
					"PostToolUse": []any{map[string]any{"hooks": []any{map[string]any{"type": "http", "url": tc.address}}}},
				}},
			}}
			_, err := HookFile(entry)
			if err == nil || !strings.Contains(err.Error(), "webhook") || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "credential-fixture") {
				t.Errorf("expected a safe webhook error naming %q, got %v", tc.want, err)
			}
		})
	}
}

func TestHookFile_RewritesAbsolutePortableDestinationOnce(t *testing.T) {
	dir := filepath.ToSlash(filepath.Join(t.TempDir(), ".grok", "hook-scripts"))
	for _, command := range []string{".agnostic-ai/scripts/guard.sh", ".grok/hook-scripts/guard.sh", dir + "/guard.sh"} {
		data, err := HookFile(spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "command": command}}, dir)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `"command": "`+dir+`/guard.sh"`) {
			t.Errorf("portable destination was not rewritten once: %s", data)
		}
	}
}

func TestHookFile_RelocatesEveryControlledScriptReference(t *testing.T) {
	for _, tc := range []struct{ dir, command, want string }{
		{"native/hooks", ".agnostic-ai/scripts/a.sh && .grok/hook-scripts/b.sh", "native/hooks/a.sh && native/hooks/b.sh"},
		{"/tmp/user/.grok/hook-scripts", "sh /tmp/user/.grok/hook-scripts/a.sh && sh .grok/hook-scripts/b.sh", "sh /tmp/user/.grok/hook-scripts/a.sh && sh /tmp/user/.grok/hook-scripts/b.sh"},
		{"native/hooks", `.agnostic-ai/scripts/a.sh && sh ".grok/hook-scripts/b.sh" && /explicit/.grok/hook-scripts/c.sh`, `native/hooks/a.sh && sh "native/hooks/b.sh" && /explicit/.grok/hook-scripts/c.sh`},
	} {
		data, err := HookFile(spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "command": tc.command}}, tc.dir)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Hooks map[string][]struct{ Hooks []struct{ Command string } }
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		groups := doc.Hooks["PreToolUse"]
		if len(groups) != 1 || len(groups[0].Hooks) != 1 {
			t.Fatalf("expected one native command: %s", data)
		}
		if got := groups[0].Hooks[0].Command; got != tc.want {
			t.Errorf("command = %q, want %q", got, tc.want)
		}
	}
}

func TestHookFile_KeepsTheNativeArgumentPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		args          []any
		want          string
		windowsReject bool
	}{
		{"safe words", "echo", []any{"a b"}, "echo 'a b'", false},
		{"quoted executable", "echo ok", []any{"a b"}, "'echo ok' 'a b'", true},
		{"apostrophe", "echo", []any{"it's"}, `echo 'it'\''s'`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := HookFile(spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "command": tc.command, "args": tc.args}})
			if runtime.GOOS == "windows" && tc.windowsReject {
				if err == nil || !strings.Contains(err.Error(), "args cannot be preserved in Windows PowerShell") {
					t.Errorf("unsafe Windows argument fold was not refused: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Hooks map[string][]struct {
					Hooks []struct{ Command string }
				}
			}
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			groups := doc.Hooks["PreToolUse"]
			if len(groups) != 1 || len(groups[0].Hooks) != 1 {
				t.Fatalf("expected one native command handler: %s", data)
			}
			command := groups[0].Hooks[0].Command
			if command != tc.want {
				t.Errorf("command = %q, want %q", command, tc.want)
			}
			if tc.name == "safe words" && runtime.GOOS != "windows" {
				if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil || string(out) != "a b\n" {
					t.Errorf("POSIX argument was not preserved: %q, %v", out, err)
				}
			}
		})
	}
}

func TestEmit_RequiresVisibleInstructionsBeforeAnyWrite(t *testing.T) {
	dir := testutil.TempCwd(t)
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), &config.Config{Gitignore: config.Gitignore{Enabled: true}}, false)
	if err == nil || !strings.Contains(err.Error(), "grok:instructions") {
		t.Fatalf("got %v", err)
	}
	if len(testutil.WalkRel(t, dir)) != 0 {
		t.Fatal("wrote output before validation")
	}
}
func TestEmit_RejectsUserIgnoredRules(t *testing.T) {
	testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %s: %v", out, err)
	}
	if err := os.WriteFile(".gitignore", []byte(".grok/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false)
	if err == nil || !strings.Contains(err.Error(), "ignored") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(".grok"); !os.IsNotExist(err) {
		t.Fatal("wrote ignored files")
	}
}
func TestEmit_WritesNativeSurfaces(t *testing.T) {
	testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		".grok/rules/style.md": {"Keep functions short."}, "backend/.grok/rules/database.md": {"Use transactions."}, ".grok/agents/reviewer.md": {"tools:", "Read", "effort: high", "maxTurns: 8"}, ".grok/skills/review/SKILL.md": {"disable-model-invocation: true", "Read the diff."}, ".grok/commands/check.md": {"$ARGUMENTS"}, ".grok/hooks/guard.json": {"PreToolUse", "a b", "AGNOSTIC_AI_TARGET", "7"}, ".grok/config.toml": {"enabled = false", "headers", "startup_timeout_sec = 30", "tool_timeout_sec = 90", `headers_helper = "sh headers.sh"`, "Bash(git push *)"}}
	for path, wants := range cases {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s missing %q: %s", path, want, data)
			}
		}
	}
	if _, err := os.Stat("AGENTS.md"); !os.IsNotExist(err) {
		t.Fatal("duplicate AGENTS.md")
	}
}
func TestEmit_ValidatesNamesAndEffortBeforeWriting(t *testing.T) {
	for _, e := range []spec.Entry{{Kind: spec.KindCommand, Name: "../escape", Body: "bad"}, {Kind: spec.KindAgent, Name: "reviewer", Meta: map[string]any{"effort": "minimal"}}, {Kind: spec.KindAgent, Name: "reviewer", Meta: map[string]any{"can": []any{}}}} {
		t.Run(string(e.Kind)+e.Name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{e}), visibleConfig(), true)
			if err == nil {
				t.Fatal("accepted invalid spec")
			}
			if len(testutil.WalkRel(t, dir)) > 0 {
				t.Fatal("wrote invalid spec")
			}
		})
	}
}
func TestEmit_PreservesUnrelatedTOML(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.MkdirAll(".grok", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".grok/config.toml", []byte("[plugins]\nenabled = [\"manual\"]\n[mcp_servers.manual]\ncommand = \"keep\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".grok/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"manual", "keep", "plugins"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("missing %s", want)
		}
	}
}
func TestKitSink_GoldenSnapshot(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	expected := filepath.Join(cwd, "testdata", "kitsink")
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false); err != nil {
		t.Fatal(err)
	}
	testutil.AssertGoldenTree(t, dir, expected)
}

func TestEmit_RejectsIgnoredCustomRuleAndUserIgnore(t *testing.T) {
	for _, userLevel := range []bool{false, true} {
		t.Run(strconv.FormatBool(userLevel), func(t *testing.T) {
			testutil.TempCwd(t)
			if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("git: %v %s", err, out)
			}
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			cfg := visibleConfig()
			cfg.Outputs = map[string]config.Output{"grok": {RulesDir: "custom/rules"}}
			ignore := ".gitignore"
			if userLevel {
				ignore = filepath.Join(home, ".gitignore")
			}
			if err := os.WriteFile(ignore, []byte("custom/\n"), 0600); err != nil {
				t.Fatal(err)
			}
			err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), cfg, true)
			if err == nil || !strings.Contains(err.Error(), "ignored") {
				t.Fatalf("got %v", err)
			}
			if _, err := os.Stat("custom"); !os.IsNotExist(err) {
				t.Fatal("dry run wrote custom path")
			}
		})
	}
}
func TestEmit_ManagedIgnoreCanReleaseRules(t *testing.T) {
	testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	before := "# >>> agnostic-ai (managed) >>>\n/.grok/\n# <<< agnostic-ai (managed) <<<\n"
	if err := os.WriteFile(".gitignore", []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".gitignore")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != before {
		t.Fatal("adapter changed ignore policy")
	}
}

func TestEmit_VisibilityAcceptsAliasedWorkingDirectory(t *testing.T) {
	root := testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	alias := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	testutil.Chdir(t, alias)
	t.Setenv("PWD", alias)
	layout, err := gitquery.LayoutAt(".")
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs("backend/.grok/rules/database.md")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Git root %s; output %s", layout.Toplevel, abs)
	if err := os.WriteFile(".gitignore", []byte("# >>> agnostic-ai (managed) >>>\n/.grok/\n# <<< agnostic-ai (managed) <<<\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false); err != nil {
		t.Fatalf("aliased worktree refused: %v", err)
	}
	for _, path := range []string{".grok/rules/style.md", "backend/.grok/rules/database.md"} {
		if data, err := os.ReadFile(path); err != nil || len(data) == 0 {
			t.Errorf("%s: no emitted rule: %v", path, err)
		}
	}
}

func TestVisibility_RejectsOutputsOutsideTheWorktree(t *testing.T) {
	testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	outside := t.TempDir()
	rules := []spec.Entry{{Kind: spec.KindRule, Name: "policy", Body: "Keep it local."}}
	for _, dir := range []string{outside, "linked"} {
		if dir == "linked" {
			if err := os.Symlink(outside, dir); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		}
		err := validateRulesVisible(rules, visibleConfig(), emit.RulesDirOpts{Dir: dir})
		if err == nil || !strings.Contains(err.Error(), "must stay inside the Git worktree") {
			t.Errorf("outside output %s was not refused: %v", dir, err)
		}
		if _, err := os.Stat(filepath.Join(outside, "policy.md")); !os.IsNotExist(err) {
			t.Error("outside rule was written")
		}
	}
}

func TestVisibility_RejectsIgnoredLexicalPathThroughInsideLink(t *testing.T) {
	root := testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	if err := os.MkdirAll("visible", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("visible", ".grok"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.WriteFile(".gitignore", []byte("/.grok/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rules := []spec.Entry{{Kind: spec.KindRule, Name: "policy", Body: "Keep it local."}}
	for _, dir := range []string{".grok/rules", filepath.Join(root, ".grok/rules")} {
		err := validateRulesVisible(rules, visibleConfig(), emit.RulesDirOpts{Dir: dir})
		if err == nil || !strings.Contains(err.Error(), "Grok skips ignored rule files") {
			t.Errorf("ignored native .grok path %s was not refused: %v", dir, err)
		}
	}
	if _, err := os.Stat("visible/rules/policy.md"); !os.IsNotExist(err) {
		t.Error("ignored rule was written through the link")
	}
}
func TestEmit_CustomPathsMoveEverySurface(t *testing.T) {
	testutil.TempCwd(t)
	cfg := visibleConfig()
	cfg.Outputs = map[string]config.Output{"grok": {Dir: "native", RulesDir: "rules", AgentsDir: "agents", SkillsDir: "skills", CommandsDir: "commands", HooksDir: "hooks", MCPFile: "mcp.toml", ConfFile: "permissions.toml"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), cfg, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"rules/style.md", "backend/rules/database.md", "agents/reviewer.md", "skills/review/SKILL.md", "commands/check.md", "hooks/guard.json", "mcp.toml", "permissions.toml"} {
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			t.Errorf("%s: %v", path, err)
		}
	}
}
func TestEmit_VisibilityUsesOnlyNativeIgnoreSources(t *testing.T) {
	testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git: %v %s", err, out)
	}
	if err := os.MkdirAll("backend", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("backend/.gitignore", []byte(".grok/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".git/info/exclude", []byte(".grok/\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), visibleConfig(), false); err != nil {
		t.Fatalf("non-native ignore channel rejected: %v", err)
	}
}
func TestEmit_CustomRootHookCommandReachesCopiedScript(t *testing.T) {
	testutil.TempCwd(t)
	if err := os.MkdirAll(".agnostic-ai/scripts", 0755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho safe\n"
	if err := os.WriteFile(".agnostic-ai/scripts/check.sh", []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := visibleConfig()
	cfg.Outputs = map[string]config.Output{"grok": {Dir: "native"}}
	b := spec.NewBundle([]spec.Entry{{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "command": ".agnostic-ai/scripts/check.sh"}}})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, cfg, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("native/hooks/check.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "native/hook-scripts/check.sh") {
		t.Errorf("wrong script path %s", data)
	}
	body, err := os.ReadFile("native/hook-scripts/check.sh")
	if err != nil || string(body) != script {
		t.Fatalf("script: %q %v", body, err)
	}
}
func TestEmit_AgentRestrictionsNeverRestoreAllTools(t *testing.T) {
	for _, tools := range []any{[]any{"Read", "typo"}, []any{"run_terminal_command"}} {
		testutil.TempCwd(t)
		entry := spec.Entry{Kind: spec.KindAgent, Name: "restricted", Meta: map[string]any{"tools": tools}}
		if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{entry}), visibleConfig(), true); err == nil {
			t.Fatalf("unsafe native tools accepted %v", tools)
		}
	}
	testutil.TempCwd(t)
	entry := spec.Entry{Kind: spec.KindAgent, Name: "restricted", Meta: map[string]any{"can": []any{"read", "web"}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{entry}), visibleConfig(), false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(".grok/agents/restricted.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Read", "WebFetch", "WebSearch", "search_tool", "use_tool"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("restriction missing %s: %s", want, got)
		}
	}
}

func TestEmit_AgentReadAliasesKeepTheSameBridgeRestrictions(t *testing.T) {
	var first string
	for _, entry := range []spec.Entry{
		{Kind: spec.KindAgent, Name: "reviewer", Meta: map[string]any{"can": []any{"read"}}},
		{Kind: spec.KindAgent, Name: "reviewer", CapabilityField: "can", Meta: map[string]any{"tools": []any{"Read"}}},
		{Kind: spec.KindAgent, Name: "reviewer", Meta: map[string]any{"tools": []any{"Read"}}},
	} {
		testutil.TempCwd(t)
		if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{entry}), visibleConfig(), false); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(".grok/agents/reviewer.md")
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = string(data)
		}
		if string(data) != first || !strings.Contains(string(data), "disallowedTools:\n  - search_tool\n  - use_tool") {
			t.Error("equivalent read aliases must emit the same MCP bridge restrictions")
		}
	}
}

func TestAgentMeta_PreservesExplicitNativeBridgeChoices(t *testing.T) {
	for _, tc := range []struct {
		name  string
		meta  map[string]any
		tools []string
		deny  []string
	}{
		{"one bridge", map[string]any{"tools": []any{"Read", "search_tool"}}, []string{"Read", "search_tool"}, []string{"use_tool"}},
		{"native override", map[string]any{"can": []any{"read"}, "x-grok": map[string]any{"tools": []any{"Read", "search_tool", "use_tool"}, "disallowedTools": []any{"grep"}}}, []string{"Read", "search_tool", "use_tool"}, []string{"grep"}},
		{"native only", map[string]any{"x-grok": map[string]any{"tools": []any{"Read"}}}, []string{"Read"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta, err := agentMeta(spec.Entry{Kind: spec.KindAgent, Name: "reviewer", Meta: tc.meta})
			if err != nil {
				t.Fatal(err)
			}
			if got := stringList(meta["disallowedTools"]); !slices.Equal(got, tc.deny) {
				t.Errorf("explicit native bridge choice changed: got %v, want %v", got, tc.deny)
			}
			if got := stringList(meta["tools"]); !slices.Equal(got, tc.tools) {
				t.Errorf("explicit native tools changed: got %v, want %v", got, tc.tools)
			}
		})
	}
}

func TestEmit_RejectsNonStringHeadersHelper(t *testing.T) {
	testutil.TempCwd(t)
	server := spec.Entry{Kind: spec.KindMCP, Name: "docs", Meta: map[string]any{"url": "https://example.com/mcp", "x-grok": map[string]any{"headers_helper": []any{"sh", "headers.sh"}}}}
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.Bundle{MCPs: []spec.Entry{server}}, visibleConfig(), false)
	if err == nil || !strings.Contains(err.Error(), "headers_helper must be a string") {
		t.Errorf("invalid helper error: %v", err)
	}
	if _, err := os.Stat(".grok/config.toml"); !os.IsNotExist(err) {
		t.Errorf("invalid helper wrote config: %v", err)
	}
}

func TestEmit_KeepsPermissionRuleTheUserWroteWhenSpecDropsIt(t *testing.T) {
	testutil.TempCwd(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(".grok", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".grok/config.toml", []byte("[permission]\nallow = [\"Bash(ls)\", \"Bash(git status)\"]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var prior []emit.MergedKey
	sess := emit.NewSession(emit.NewNotes(io.Discard))
	sess.StartDetailedRecording()
	settings := spec.NewBundle([]spec.Entry{{Kind: spec.KindSettings, Name: "permissions", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"Bash(ls)", "Bash(pwd)"}}}}})
	if err := New().Emit(sess, settings, visibleConfig(), false); err != nil {
		t.Fatal(err)
	}
	for _, file := range sess.StopDetailedRecording() {
		if filepath.Clean(file.Path) == filepath.Join(".grok", "config.toml") {
			prior = file.Keys
		}
	}
	if len(prior) == 0 {
		t.Fatal("sync recorded no claim in config.toml")
	}
	if _, _, err := emit.NewSession(emit.NewNotes(io.Discard)).ReleaseMergedTOML(filepath.Join(".grok", "config.toml"), prior, false, false, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".grok/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"Bash(ls)"`) || !strings.Contains(string(data), `"Bash(git status)"`) || strings.Contains(string(data), "Bash(pwd)") {
		t.Errorf("dropping the spec did not leave exactly the user's rules:\n%s", data)
	}
}
