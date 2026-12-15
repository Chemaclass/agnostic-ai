package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestDoctor_ReportsCodexHookTrustInTextAndJSON(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	t.Setenv("CODEX_HOME", t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/hooks/guard.yaml", "event: PreToolUse\nmatcher: Bash\ncommand: guard-env\n")
	root := NewRootCmd("test")
	root.SetArgs([]string{"sync"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	root = NewRootCmd("test")
	root.SetOut(&output)
	root.SetErr(&output)
	root.SetArgs([]string{"doctor", "-t", "codex"})
	err := root.Execute()
	if err == nil {
		t.Error("doctor passed with an untrusted guard")
	}
	if got := output.String(); !strings.Contains(got, "guard-env") || !strings.Contains(got, "untrusted") || !strings.Contains(got, "/hooks") || strings.Contains(got, "All checks passed") {
		t.Errorf("missing doctor trust diagnosis: %s", got)
	}
	output.Reset()
	root = NewRootCmd("test")
	root.SetOut(&output)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"doctor", "--json", "-t", "codex"})
	if err := root.Execute(); err == nil {
		t.Error("JSON doctor passed with an untrusted guard")
	}
	var report map[string]json.RawMessage
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("JSON doctor: %v: %s", err, output.String())
	}
	if !bytes.Contains(report["hook_trust"], []byte("untrusted")) {
		t.Errorf("JSON missing hook trust: %s", output.String())
	}
}

func TestSyncUser_CodexHookTrustUsesMergedCommandsAndPreservesState(t *testing.T) {
	hash := "sha256:fd022754fe4b7274aa51f6229943be4f6bb80d966b69cffe4d793578e14ce6e8"
	if runtime.GOOS == "windows" {
		hash = "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc"
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexHome, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", codexHome)
	source := filepath.Join(home, "source")
	t.Setenv("AGNOSTIC_AI_HOME", source)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [codex]\n")
	writeFile(t, filepath.Join(source, "hooks", "guard.yaml"), "event: PreToolUse\nmatcher: Bash\ncommand: guard-env\n")
	writeFile(t, filepath.Join(source, "settings", "model.yaml"), "model: gpt-test\n")
	state := "[hooks.state.\"retained-key\"]\ntrusted_hash = \"sha256:retained\"\nenabled = false\n"
	writeFile(t, filepath.Join(codexHome, "config.toml"), state)
	writeFile(t, filepath.Join(codexHome, "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"handwritten"}]}]}}`)
	var output, notes bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&output)
	root.SetErr(&notes)
	root.SetArgs([]string{"sync", "--scope", "user", "--only", "codex"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := notes.String()
	command := "export AGNOSTIC_AI_TARGET=codex; guard-env"
	if runtime.GOOS == "windows" {
		command = "guard-env"
	}
	if !strings.Contains(got, command) || !strings.Contains(got, "handwritten") || !strings.Contains(got, "/hooks") {
		t.Errorf("missing merged hook trust notes: %s", got)
	}
	config, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(config, []byte("trusted_hash = \"sha256:retained\"")) || !bytes.Contains(config, []byte("enabled = false")) {
		t.Errorf("user state was changed: %s", config)
	}

	resolvedHome, err := filepath.EvalSymlinks(codexHome)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(resolvedHome, "hooks.json") + ":pre_tool_use:0:0"
	trusted := append(slices.Clip(config), []byte(fmt.Sprintf("\n[hooks.state.%q]\ntrusted_hash = %q\n", key, hash))...)
	writeFile(t, filepath.Join(codexHome, "config.toml"), string(trusted))
	body, err := os.ReadFile(filepath.Join(codexHome, "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	findings, err := codex.HookTrustFindings(filepath.Join(codexHome, "hooks.json"), body)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Hook != "handwritten" {
		t.Errorf("merged final export command did not match runtime trust: %+v", findings)
	}
}

func TestDoctor_ReportsDisabledCodexHookWithoutFailure(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/hooks/guard.yaml", "event: PreToolUse\nmatcher: Bash\ncommand: guard-env\n")
	root := NewRootCmd("test")
	root.SetArgs([]string{"sync"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(cwd, ".codex/hooks.json") + ":pre_tool_use:0:0"
	writeFile(t, filepath.Join(home, "config.toml"), fmt.Sprintf("[hooks.state.%q]\nenabled = false\n", key))
	var output bytes.Buffer
	root = NewRootCmd("test")
	root.SetOut(&output)
	root.SetErr(&output)
	root.SetArgs([]string{"doctor", "-t", "codex"})
	if err := root.Execute(); err != nil {
		t.Errorf("intentional disabling failed doctor: %v", err)
	}
	if !strings.Contains(output.String(), "disabled") {
		t.Errorf("disabled hook not reported: %s", output.String())
	}
}

func TestDoctor_ReportsUserCodexHooksAndMalformedUserConfig(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	writeFile(t, filepath.Join(home, "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"user-guard"}]}]}}`)
	cfg, err := config.Load(".")
	if err != nil {
		t.Fatal(err)
	}
	findings := collectCodexHookTrust(cfg, []string{"codex"})
	if len(findings) != 1 || findings[0].Hook != "user-guard" || findings[0].Status != "untrusted" {
		t.Errorf("user hook not inspected: %+v", findings)
	}
	writeFile(t, filepath.Join(home, "config.toml"), "[broken")
	findings = collectCodexHookTrust(cfg, []string{"codex"})
	if len(findings) != 1 || findings[0].Status != "unknown" || !strings.Contains(findings[0].Problem, "config.toml") {
		t.Errorf("malformed trust config not diagnosed: %+v", findings)
	}
	if got := collectCodexHookTrust(cfg, []string{"claude"}); len(got) != 0 {
		t.Errorf("inspected unselected Codex: %+v", got)
	}
}

func TestDoctor_ReportsNullCodexHookGroupsInTextAndJSON(t *testing.T) {
	cases := []struct{ name, body string }{
		{"null group", `{"hooks":{"PreToolUse":[null]}}`},
		{"null handlers", `{"hooks":{"PreToolUse":[{"hooks":null}]}}`},
		{"null handler", `{"hooks":{"PreToolUse":[{"hooks":[null]}]}}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			dir := setupFixture(t)
			testutil.Chdir(t, dir)
			silence(t)
			home := t.TempDir()
			t.Setenv("CODEX_HOME", home)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
			root := NewRootCmd("test")
			root.SetArgs([]string{"sync"})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(home, "hooks.json"), test.body)
			var text bytes.Buffer
			root = NewRootCmd("test")
			root.SetOut(&text)
			root.SetErr(&text)
			root.SetArgs([]string{"doctor", "-t", "codex"})
			if err := root.Execute(); err == nil {
				t.Error("doctor accepted malformed hooks")
			}
			if !strings.Contains(text.String(), "cannot check hook trust") || strings.Contains(text.String(), "All checks passed") {
				t.Errorf("missing malformed hooks diagnosis: %s", text.String())
			}
			var output bytes.Buffer
			root = NewRootCmd("test")
			root.SetOut(&output)
			root.SetErr(&bytes.Buffer{})
			root.SetArgs([]string{"doctor", "--json", "-t", "codex"})
			if err := root.Execute(); err == nil {
				t.Error("JSON doctor accepted malformed hooks")
			}
			var report struct {
				HookTrust []struct{ Status, Problem string } `json:"hook_trust"`
			}
			if err := json.Unmarshal(output.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if len(report.HookTrust) != 1 || report.HookTrust[0].Status != "unknown" || report.HookTrust[0].Problem == "" {
				t.Errorf("missing unknown diagnostic: %s", output.String())
			}
		})
	}
}

// Codex reads a linked worktree's project hooks, and their trust, from the
// main checkout (#5344).
func TestCodexHookTrust_LinkedWorktreeUsesTheMainCheckout(t *testing.T) {
	testutil.HideUserGitSettings(t)
	hash := "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc"
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	main := setupFixture(t)
	writeFile(t, filepath.Join(main, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(main, ".agnostic-ai/hooks/guard.yaml"), "event: PreToolUse\nmatcher: Bash\ncommand: guard-env\n")
	testutil.RunGit(t, main, "init", "-q")
	testutil.RunGit(t, main, "add", ".")
	testutil.RunGit(t, main, "commit", "-q", "-m", "init")
	worktree := filepath.Join(t.TempDir(), "wt")
	testutil.RunGit(t, main, "worktree", "add", "-q", "--detach", worktree)
	clone := filepath.Join(t.TempDir(), "clone")
	testutil.RunGit(t, main, "clone", "-q", main, clone)
	run := func(dir string, args ...string) (string, error) {
		t.Helper()
		testutil.Chdir(t, dir)
		var output bytes.Buffer
		root := NewRootCmd("test")
		root.SetOut(&output)
		root.SetErr(&output)
		root.SetArgs(args)
		err := root.Execute()
		return output.String(), err
	}
	if out, err := run(main, "sync"); err != nil {
		t.Fatalf("sync main: %v\n%s", err, out)
	}
	realMain, err := filepath.EvalSymlinks(main)
	if err != nil {
		t.Fatal(err)
	}
	mainHooks := filepath.Join(realMain, ".codex", "hooks.json")
	// A body whose hash the test knows; Codex runs this file, not the worktree's.
	writeFile(t, mainHooks, `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"guard-env"}]}]}}`)
	trust := func(hash string) {
		writeFile(t, filepath.Join(home, "config.toml"), fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", mainHooks+":pre_tool_use:0:0", hash))
	}

	// Before its first sync the worktree has no hooks file; Codex still
	// runs the main checkout's.
	trust("sha256:old")
	out, err := run(worktree, "doctor", "-t", "codex")
	if err == nil || !strings.Contains(out, "modified") || !strings.Contains(out, mainHooks) {
		t.Errorf("doctor in an unsynced linked worktree missed the main checkout's modified hook: %v\n%s", err, out)
	}
	cfg, err := config.Load(".")
	if err != nil {
		t.Fatal(err)
	}
	if got := overviewCodexTrustFindings(cfg); len(got) != 1 || !strings.Contains(got[0].Message, "modified") || got[0].Path != filepath.ToSlash(mainHooks) {
		t.Errorf("overview in an unsynced linked worktree = %+v", got)
	}

	trust(hash)
	out, err = run(worktree, "sync")
	if err != nil {
		t.Fatalf("sync worktree: %v\n%s", err, out)
	}
	if strings.Contains(out, "review and trust") {
		t.Errorf("sync in a linked worktree asked to trust the main checkout's trusted hook:\n%s", out)
	}
	if out, err := run(worktree, "doctor", "-t", "codex"); err != nil || strings.Contains(out, "untrusted") {
		t.Errorf("doctor in a linked worktree: %v\n%s", err, out)
	}

	trust("sha256:old")
	out, err = run(worktree, "doctor", "-t", "codex")
	if err == nil || !strings.Contains(out, "modified") || !strings.Contains(out, mainHooks) || strings.Contains(out, worktree) {
		t.Errorf("doctor in a linked worktree did not name the main checkout's modified hook: %v\n%s", err, out)
	}

	if err := os.Remove(mainHooks); err != nil {
		t.Fatal(err)
	}
	out, err = run(worktree, "sync")
	if err != nil || !strings.Contains(out, mainHooks) || !strings.Contains(out, "run sync in the main checkout") {
		t.Errorf("sync in a linked worktree did not say the main checkout has no hooks file: %v\n%s", err, out)
	}
	out, err = run(worktree, "doctor", "-t", "codex")
	if err == nil || !strings.Contains(out, "run sync in the main checkout") {
		t.Errorf("doctor in a linked worktree did not say the main checkout has no hooks file: %v\n%s", err, out)
	}

	trust(hash)
	if out, err := run(clone, "sync"); err != nil {
		t.Fatalf("sync clone: %v\n%s", err, out)
	}
	out, err = run(clone, "doctor", "-t", "codex")
	cloneHooks := filepath.Join(clone, ".codex", "hooks.json")
	if err == nil || !strings.Contains(out, "untrusted") || !strings.Contains(out, cloneHooks) {
		t.Errorf("a separate clone borrowed the main checkout's trust: %v\n%s", err, out)
	}
}
