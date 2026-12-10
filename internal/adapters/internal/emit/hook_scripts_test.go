package emit

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSourceToolFromHookCommand(t *testing.T) {
	cases := []struct {
		cmd, wantTool string
		wantOK        bool
	}{
		{".claude/hooks/x.sh", "claude", true},
		{".codex/hooks/x.sh", "codex", true},
		{".gemini/hooks/x.sh", "gemini", true},
		{"gofmt", "", false},
		{".claude/agents/y.md", "", false},
		{"./hooks/x.sh", "", false},
		{"", "", false},
		// shell-expansion wrapped form — common in hooks.json (#264)
		{`"$(git rev-parse --show-toplevel)/.codex/hooks/protect-files.sh"`, "codex", true},
		{`"$(git rev-parse --show-toplevel)/.claude/hooks/x.sh"`, "claude", true},
	}
	for _, c := range cases {
		tool, ok := SourceToolFromHookCommand(c.cmd)
		if tool != c.wantTool || ok != c.wantOK {
			t.Errorf("SourceToolFromHookCommand(%q) = (%q, %v), want (%q, %v)", c.cmd, tool, ok, c.wantTool, c.wantOK)
		}
	}
}

func TestMaterializeHookScript_CopiesSourceToolStashIntoTargetHooks(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.MkdirAll(".agnostic-ai/scripts/claude", 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte("#!/usr/bin/env bash\necho protect\n")
	if err := os.WriteFile(".agnostic-ai/scripts/claude/protect-files.sh", body, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := NewSession(NewNotes(io.Discard)).MaterializeHookScript(".codex/hooks/protect-files.sh", "codex", "claude", false); err != nil {
		t.Fatalf("materialize: %v", err)
	}

	out, err := os.ReadFile(filepath.Join(dir, ".codex/hooks/protect-files.sh"))
	if err != nil {
		t.Fatalf("expected emitted hook script under .codex/hooks/: %v", err)
	}
	if string(out) != string(body) {
		t.Errorf("body mismatch: %q vs %q", out, body)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, ".codex/hooks/protect-files.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Errorf("expected executable bit preserved, got %v", info.Mode().Perm())
		}
	}
}

func TestMaterializeHookScript_TargetVariantWinsOverSourceTool(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.MkdirAll(".agnostic-ai/scripts/codex", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".agnostic-ai/scripts/claude", 0o755); err != nil {
		t.Fatal(err)
	}
	codexBody := []byte("codex-specific\n")
	claudeBody := []byte("claude-specific\n")
	if err := os.WriteFile(".agnostic-ai/scripts/codex/protect-files.sh", codexBody, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".agnostic-ai/scripts/claude/protect-files.sh", claudeBody, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := NewSession(NewNotes(io.Discard)).MaterializeHookScript(".codex/hooks/protect-files.sh", "codex", "claude", false); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(dir, ".codex/hooks/protect-files.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(codexBody) {
		t.Errorf("expected target-specific variant to win, got %q", out)
	}
}

func TestMaterializeHookScript_FallsBackToUnifiedScript(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.MkdirAll(".agnostic-ai/scripts", 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte("unified\n")
	if err := os.WriteFile(".agnostic-ai/scripts/protect-files.sh", body, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := NewSession(NewNotes(io.Discard)).MaterializeHookScript(".codex/hooks/protect-files.sh", "codex", "claude", false); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(dir, ".codex/hooks/protect-files.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(body) {
		t.Errorf("expected unified variant body, got %q", out)
	}
}

func TestMaterializeHookScript_NoStashIsNoOp(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := NewSession(NewNotes(io.Discard)).MaterializeHookScript(".codex/hooks/missing.sh", "codex", "claude", false); err != nil {
		t.Errorf("missing stash should be a no-op, got error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/hooks/missing.sh")); !os.IsNotExist(err) {
		t.Errorf("no body should be created when stash is empty, err=%v", err)
	}
}

func TestMaterializeHookScript_IgnoresNonHookCommand(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := NewSession(NewNotes(io.Discard)).MaterializeHookScript("gofmt", "codex", "", false); err != nil {
		t.Errorf("expected no-op for non-hook command, got %v", err)
	}
}

// Regression for #264: codex hooks.json wraps the script path in a shell
// expansion (`"$(git rev-parse --show-toplevel)/.codex/hooks/x.sh"`).
// MaterializeHookScript must extract the basename and copy the stashed
// body anyway, otherwise the emitted hooks.json references files that
// never get materialized.
func TestMaterializeHookScript_HandlesShellExpansionWrappedPath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.MkdirAll(".agnostic-ai/scripts/codex", 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte("#!/usr/bin/env bash\necho protect\n")
	if err := os.WriteFile(".agnostic-ai/scripts/codex/protect-files.sh", body, 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := `"$(git rev-parse --show-toplevel)/.codex/hooks/protect-files.sh"`
	if err := NewSession(NewNotes(io.Discard)).MaterializeHookScript(cmd, "codex", "codex", false); err != nil {
		t.Fatalf("materialize: %v", err)
	}

	out, err := os.ReadFile(filepath.Join(dir, ".codex/hooks/protect-files.sh"))
	if err != nil {
		t.Fatalf("expected emitted hook script under .codex/hooks/: %v", err)
	}
	if string(out) != string(body) {
		t.Errorf("body mismatch: %q vs %q", out, body)
	}
}

func stashHookScript(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(".agnostic-ai/scripts/claude", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".agnostic-ai/scripts/claude/protect-files.sh", []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A hook script listed under sync.unmanaged is user-owned: sync never
// overwrites it and reports the skip (#789).
func TestMaterializeHookScript_SkipsUnmanagedScript(t *testing.T) {
	t.Chdir(t.TempDir())
	stashHookScript(t, "#!/bin/sh\necho stash\n")
	const dst = ".codex/hooks/protect-files.sh"
	if err := os.MkdirAll(".codex/hooks", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("hand-edited\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sess := NewSession(NewNotes(io.Discard))
	sess.SetUnmanaged([]string{dst})

	if err := sess.MaterializeHookScript(dst, "codex", "claude", false); err != nil {
		t.Fatalf("materialize: %v", err)
	}

	if got, _ := os.ReadFile(dst); string(got) != "hand-edited\n" {
		t.Errorf("user-owned script overwritten: %q", got)
	}
	if skips := sess.UnmanagedSkips(); len(skips) != 1 || skips[0] != dst {
		t.Errorf("UnmanagedSkips=%v, want [%s]", skips, dst)
	}
}

// The script write goes through detailed recording, so the sync ledger
// sees it with a content sum and can sweep it once the hook is gone.
func TestMaterializeHookScript_RecordsWriteWithSum(t *testing.T) {
	t.Chdir(t.TempDir())
	body := "#!/bin/sh\necho stash\n"
	stashHookScript(t, body)
	sess := NewSession(NewNotes(io.Discard))
	sess.StartDetailedRecording()

	if err := sess.MaterializeHookScript(".codex/hooks/protect-files.sh", "codex", "claude", false); err != nil {
		t.Fatalf("materialize: %v", err)
	}

	writes := sess.StopDetailedRecording()
	if len(writes) != 1 || writes[0].Path != ".codex/hooks/protect-files.sh" || writes[0].Sum != ContentSum(body) {
		t.Errorf("writes=%+v, want one create with the body sum", writes)
	}
}

// A failed sync rolls the script back like any other output.
func TestMaterializeHookScript_RollbackRestoresPriorScript(t *testing.T) {
	t.Chdir(t.TempDir())
	stashHookScript(t, "#!/bin/sh\necho new\n")
	const dst = ".codex/hooks/protect-files.sh"
	if err := os.MkdirAll(".codex/hooks", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sess := NewSession(NewNotes(io.Discard))
	sess.StartTransaction()

	if err := sess.MaterializeHookScript(dst, "codex", "claude", false); err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if err := sess.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if got, _ := os.ReadFile(dst); string(got) != "old\n" {
		t.Errorf("rollback did not restore script: %q", got)
	}
}

func TestMaterializeHookScripts_WritesNeutralThenStashedScriptsInHookOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	for path, body := range map[string]string{
		".agnostic-ai/scripts/guard.sh":          "neutral\n",
		".agnostic-ai/scripts/claude/protect.sh": "protect\n",
		".agnostic-ai/scripts/claude/first.sh":   "first\n",
		".agnostic-ai/scripts/claude/second.sh":  "second\n",
		".agnostic-ai/scripts/claude/native.sh":  "native\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	hooks := []spec.Entry{
		{Kind: spec.KindHook, Name: "stashed", Meta: map[string]any{"event": "PreToolUse", "command": ".claude/hooks/protect.sh"}},
		{Kind: spec.KindHook, Name: "plain", Meta: map[string]any{"event": "PreToolUse", "command": "gofmt -l ."}},
		{Kind: spec.KindHook, Name: "neutral", Meta: map[string]any{"event": "PreToolUse", "command": "sh .agnostic-ai/scripts/guard.sh"}},
		{Kind: spec.KindHook, Name: "list", Meta: map[string]any{"event": "PostToolUse", "command": []any{".claude/hooks/second.sh", ".claude/hooks/first.sh"}}},
		{Kind: spec.KindHook, Name: "native", Meta: map[string]any{"event": "PostToolUse", "command": "true", "x-gemini": map[string]any{"hooks": []any{
			map[string]any{"type": "command", "command": ".claude/hooks/native.sh"},
		}}}},
	}
	for _, target := range []string{"claude", "codex", "cline", "cursor", "gemini"} {
		t.Run(target, func(t *testing.T) {
			sess := NewSession(NewNotes(io.Discard))
			sess.StartCapture()
			if err := sess.MaterializeHookScripts(hooks, target, false); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, file := range sess.StopCapture() {
				mode := file.Mode.Perm().String()
				if runtime.GOOS == "windows" {
					mode = "-rwxr-xr-x"
				}
				got = append(got, filepath.ToSlash(file.Path)+"="+file.Content+" "+mode)
			}
			dir := "." + target + "/hooks/"
			want := []string{
				HookScriptsDir(target) + "/guard.sh=neutral\n -rwxr-xr-x",
				dir + "protect.sh=protect\n -rwxr-xr-x",
				dir + "second.sh=second\n -rwxr-xr-x",
				dir + "first.sh=first\n -rwxr-xr-x",
			}
			if target == "gemini" {
				want = append(want, dir+"native.sh=native\n -rwxr-xr-x")
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("writes = %q, want %q", got, want)
			}
		})
	}
}

func TestHookSourceCommands_PlainTargetsReadTheCommandField(t *testing.T) {
	hooks := []spec.Entry{
		{Meta: map[string]any{"command": "sh .agnostic-ai/scripts/guard.sh"}},
		{Meta: map[string]any{"command": []any{".claude/hooks/a.sh", "gofmt -l ."}}},
		{Meta: map[string]any{"command": "x", "x-codex": map[string]any{"command": "y"}, "args": []any{"--flag"}}},
		{Meta: map[string]any{}},
	}
	for _, target := range []string{"claude", "codex", "cline", "cursor"} {
		for _, hook := range hooks {
			got, _ := HookSourceCommands(hook, target)
			if want := HookCommands(hook.Meta["command"]); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: HookSourceCommands(%v) = %q, want %q", target, hook.Meta, got, want)
			}
		}
	}
}

// legacyNativeHookCommands is the per-adapter lookup gemini and qwen
// carried before they shared HookSourceCommands.
func legacyNativeHookCommands(h spec.Entry, target string) []string {
	native, _ := h.Meta["x-"+target].(map[string]any)
	if raw, exists := native["hooks"]; exists {
		var commands []string
		for _, meta := range HookCommandEntries(raw) {
			commands = append(commands, meta["command"].(string))
		}
		return commands
	}
	return HookCommands(ResolveMeta(h.Meta, target)["command"])
}

func TestHookSourceCommands_MatchesNativeHookLookup(t *testing.T) {
	for _, target := range []string{"gemini", "qwen"} {
		cases := map[string]map[string]any{
			"no native block": {"command": "sh .agnostic-ai/scripts/guard.sh"},
			"native override": {"command": "a", "x-" + target: map[string]any{"command": "b"}},
			"two handlers": {"command": "ignored", "x-" + target: map[string]any{"hooks": []any{
				map[string]any{"type": "command", "command": ".claude/hooks/one.sh"},
				map[string]any{"type": "command", "command": "two --flag"},
			}}},
			"string command":      {"command": "only"},
			"list command":        {"command": []any{"first", "second"}},
			"nil native hooks":    {"command": "a", "x-" + target: map[string]any{"hooks": nil}},
			"scalar native hooks": {"command": "a", "x-" + target: map[string]any{"hooks": "nope"}},
			"prompt and empty handlers": {"command": "a", "x-" + target: map[string]any{"hooks": []any{
				map[string]any{"type": "prompt", "prompt": "p"},
				map[string]any{"type": "command", "command": ""},
				map[string]any{"type": "command", "command": "kept"},
			}}},
			"native block not a map": {"command": "a", "x-" + target: "nope"},
			"nil meta":               nil,
		}
		for name, meta := range cases {
			t.Run(target+"/"+name, func(t *testing.T) {
				hook := spec.Entry{Meta: meta}
				got, _ := HookSourceCommands(hook, target)
				if want := legacyNativeHookCommands(hook, target); !reflect.DeepEqual(got, want) {
					t.Errorf("HookSourceCommands = %q, want %q", got, want)
				}
			})
		}
	}
}

func TestHookScripts_UseDeclaredCommandsAndWindowsForm(t *testing.T) {
	t.Chdir(t.TempDir())
	const target = "example-command-tool"
	declareTestHookForm(t, target, HookCommandForm{
		CommandsOnly: true, HandlerListKey: "handlers", Windows: HookWindowsLiteralWithArgs,
	})
	testutil.WriteFile(t, ".agnostic-ai/scripts/native.sh", "native\n")
	testutil.WriteFile(t, ".agnostic-ai/scripts/windows probe.sh", "windows\n")
	native := spec.Entry{Meta: map[string]any{
		"event": "PreToolUse", "command": "sh .agnostic-ai/scripts/absent.sh",
		"x-" + target: map[string]any{"handlers": []any{
			map[string]any{"type": "prompt", "prompt": "Review the example"},
			map[string]any{"type": "command", "command": "sh .agnostic-ai/scripts/native.sh"},
		}},
	}}
	if got, literal := HookSourceCommands(native, target); literal || !reflect.DeepEqual(got, []string{"sh .agnostic-ai/scripts/native.sh"}) {
		t.Errorf("native commands = %q, literal = %v", got, literal)
	}
	hooks := []spec.Entry{native,
		{Meta: map[string]any{"event": "PreToolUse", "type": "agent", "command": "sh .agnostic-ai/scripts/absent.sh"}},
		{Meta: map[string]any{"event": "PreToolUse", "args": []any{"--check"}, "commandWindows": ".agnostic-ai/scripts/windows probe.sh"}},
	}
	if err := NewSession(NewNotes(io.Discard)).MaterializeNeutralHookScripts(hooks, target, "output/hooks", false); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"native.sh": "native\n", "windows probe.sh": "windows\n"} {
		body, err := os.ReadFile(filepath.Join("output/hooks", name))
		if err != nil || string(body) != want {
			t.Errorf("%s = %q, %v, want %q", name, body, err, want)
		}
	}
}

func TestHookScripts_UseDeclaredPromptFilter(t *testing.T) {
	t.Chdir(t.TempDir())
	const target = "example-prompt-tool"
	declareTestHookForm(t, target, HookCommandForm{SkipPrompt: true})
	testutil.WriteFile(t, ".agnostic-ai/scripts/agent.sh", "agent\n")
	hooks := []spec.Entry{
		{Meta: map[string]any{"event": "PreToolUse", "type": "prompt", "command": "sh .agnostic-ai/scripts/absent.sh"}},
		{Meta: map[string]any{"event": "PreToolUse", "type": "agent", "command": "sh .agnostic-ai/scripts/agent.sh"}},
	}
	if err := NewSession(NewNotes(io.Discard)).MaterializeNeutralHookScripts(hooks, target, "output/hooks", false); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile("output/hooks/agent.sh"); err != nil || string(body) != "agent\n" {
		t.Errorf("agent.sh = %q, %v", body, err)
	}
}

func declareTestHookForm(t *testing.T, target string, form HookCommandForm) {
	t.Helper()
	previous := TargetDeclarations
	table := *previous()
	table.Targets = maps.Clone(table.Targets)
	table.Targets[target] = &Declarations{HookPaths: HookPaths{CommandForm: form}}
	TargetDeclarations = func() *DeclarationTable { return &table }
	t.Cleanup(func() { TargetDeclarations = previous })
}
