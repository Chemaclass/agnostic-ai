package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_HookTrustNamesInactiveHookWithoutTrustingIt(t *testing.T) {
	testutil.TempCwd(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	original := "model = \"test\"\n"
	path := filepath.Join(home, "config.toml")
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	collector, notes := captureNotes()
	entry := spec.Entry{Kind: spec.KindHook, Name: "env-guard", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "guard-env"}}
	if err := New().Emit(emit.NewSession(collector), spec.NewBundle([]spec.Entry{entry}), &config.Config{OnUnsupported: "error"}, false); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	if got := notes.String(); !strings.Contains(got, "guard-env") || !strings.Contains(got, "untrusted") || !strings.Contains(got, "/hooks") {
		t.Errorf("missing trust setup note: %s", got)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("user trust config changed: %s", got)
	}
}

func TestHookTrust_RuntimeHashFixtures(t *testing.T) {
	raw, err := os.ReadFile("testdata/hook-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name, Event, Matcher, Platform, Hash, Canonical string
		Handler                                         map[string]any
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fixtures); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			group := map[string]any{"matcher": fixture.Matcher, "hooks": []any{fixture.Handler}}
			body, err := json.Marshal(map[string]any{"hooks": map[string]any{fixture.Event: []any{group}}})
			if err != nil {
				t.Fatal(err)
			}
			eventKey := ""
			for _, event := range hookTrustEvents {
				if event.name == fixture.Event {
					eventKey = event.key
				}
			}
			path := "/project/.codex/hooks.json"
			key := fmt.Sprintf("%s:%s:0:0", path, eventKey)
			config := []byte(fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", key, fixture.Hash))
			findings, err := inspectHookTrust(path, body, config, fixture.Platform)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != 0 {
				t.Errorf("runtime fixture hash not recognized: %+v; identity %s", findings, fixture.Canonical)
			}
		})
	}
}

func TestHookTrust_ModifiedDisabledAndProjectState(t *testing.T) {
	body := []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"guard-env"}]}]}}`)
	path := "/project/.codex/hooks.json"
	key := path + ":pre_tool_use:0:0"
	hash := "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc"
	config := []byte(fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", key, hash))
	findings, err := inspectHookTrust(path, bytes.ReplaceAll(body, []byte("guard-env"), []byte("changed-guard")), config, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Status != "modified" {
		t.Errorf("changed command trusted: %+v", findings)
	}
	config = append(config, []byte("enabled = false\n")...)
	findings, err = inspectHookTrust(path, body, config, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Status != "disabled" {
		t.Errorf("disabled hook status: %+v", findings)
	}
	findings, err = inspectHookTrust(path, body, nil, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Status != "untrusted" {
		t.Errorf("missing USER state status: %+v", findings)
	}
}

func TestHookTrust_UserConfigOnlyAndCodexHomeAlias(t *testing.T) {
	testutil.TempCwd(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(home, alias); err != nil {
		t.Skipf("symlink: %v", err)
	}
	t.Setenv("CODEX_HOME", alias)
	body := []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"guard-env"}]}]}}`)
	config := fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", filepath.Join(dir, ".codex/hooks.json")+":pre_tool_use:0:0", "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc")
	if err := os.MkdirAll(".codex", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".codex/config.toml", []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	findings, err := HookTrustFindings(".codex/../.codex/hooks.json", body)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Status != "untrusted" {
		t.Errorf("project state accepted: %+v", findings)
	}
	resolvedHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(resolvedHome, "hooks.json") + ":pre_tool_use:0:0"
	config = fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", key, "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc")
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	findings, err = HookTrustFindings(filepath.Join(alias, "hooks.json"), body)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Errorf("canonical CODEX_HOME state not recognized: %+v", findings)
	}
}

func TestHookTrust_MalformedConfigAndInvalidMCPInput(t *testing.T) {
	body := []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"guard"}]}]}}`)
	if _, err := inspectHookTrust("/hooks.json", body, []byte("[broken"), "linux"); err == nil {
		t.Error("malformed user config accepted")
	}
	body = []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"mcp_tool","server":"s","tool":"t","input":{"bad":null}}]}]}}`)
	if _, err := inspectHookTrust("/hooks.json", body, nil, "linux"); err == nil {
		t.Error("runtime-invalid MCP input accepted")
	}
}

func TestEmit_HookTrustDryRunAndCapture(t *testing.T) {
	testutil.TempCwd(t)
	t.Setenv("CODEX_HOME", t.TempDir())
	entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "command": "guard"}}
	collector, notes := captureNotes()
	if err := New().Emit(emit.NewSession(collector), spec.NewBundle([]spec.Entry{entry}), &config.Config{OnUnsupported: "silent"}, true); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	if !strings.Contains(notes.String(), "/hooks") {
		t.Errorf("dry-run lacks trust preview: %s", notes.String())
	}
	if _, err := os.Stat(".codex/hooks.json"); !os.IsNotExist(err) {
		t.Errorf("dry-run wrote hooks: %v", err)
	}
	notes.Reset()
	sess := emit.NewSession(collector)
	sess.StartCapture()
	if err := New().Emit(sess, spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	if notes.Len() != 0 {
		t.Errorf("capture inspected host trust: %s", notes.String())
	}
}

func TestHookTrust_GroupIndexesAndMalformedState(t *testing.T) {
	path := "/project/.codex/hooks.json"
	body := []byte(`{"hooks":{"PreToolUse":[{"matcher":"ignored","hooks":[{"type":"prompt"}]},{"matcher":"Bash","hooks":[{"type":"agent"},{"type":"command","command":"guard-env"}]}]}}`)
	config := []byte(fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", path+":pre_tool_use:1:1", "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc"))
	findings, err := inspectHookTrust(path, body, config, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Errorf("hash included sibling handlers or changed indexes: %+v", findings)
	}
	config = append(config, []byte("enabled = 'bad'\n")...)
	findings, err = inspectHookTrust(path, body, config, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Status != "untrusted" {
		t.Errorf("malformed state partially trusted: %+v", findings)
	}
}

func TestEmit_HookTrustDoesNotClaimAnUnmanagedFileWasInstalled(t *testing.T) {
	testutil.TempCwd(t)
	t.Setenv("CODEX_HOME", t.TempDir())
	collector, notes := captureNotes()
	sess := emit.NewSession(collector)
	sess.SetUnmanaged([]string{".codex/hooks.json"})
	entry := spec.Entry{Kind: spec.KindHook, Meta: map[string]any{"event": "Stop", "command": "guard"}}
	if err := New().Emit(sess, spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	if strings.Contains(notes.String(), "/hooks") {
		t.Errorf("claimed trust status for skipped output: %s", notes.String())
	}
}

func TestEmit_HookTrustRecognizesUserTrustAndChangedCommand(t *testing.T) {
	hash := "sha256:fd022754fe4b7274aa51f6229943be4f6bb80d966b69cffe4d793578e14ce6e8"
	if runtime.GOOS == "windows" {
		hash = "sha256:e9d9cf155ba9ce2edebca3b635c99c5aa19d57db27499690a9f260388ada88fc"
	}
	testutil.TempCwd(t)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	key := filepath.Join(dir, ".codex/hooks.json") + ":pre_tool_use:0:0"
	userConfig := fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = %q\n", key, hash)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(userConfig), 0600); err != nil {
		t.Fatal(err)
	}
	collector, notes := captureNotes()
	entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "guard-env"}}
	if err := New().Emit(emit.NewSession(collector), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	if strings.Contains(notes.String(), "/hooks") {
		t.Errorf("already trusted hook reported: %s", notes.String())
	}
	notes.Reset()
	// Without a ledger the old entry would count as the user's; sync's
	// ledger claims it, so it goes, which removing the file stands for.
	if err := os.Remove(".codex/hooks.json"); err != nil {
		t.Fatal(err)
	}
	entry.Meta["command"] = "changed-guard"
	if err := New().Emit(emit.NewSession(collector), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	if !strings.Contains(notes.String(), "modified") || !strings.Contains(notes.String(), "changed-guard") {
		t.Errorf("changed hook status: %s", notes.String())
	}
}

func TestHookTrust_RejectsMalformedHooksFile(t *testing.T) {
	for _, body := range []string{`null`, `{"version":1,"hooks":{}}`, `{"hooks":{"Stop":[{"hooks":[{"command":"guard"}]}]}}`, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"guard","async":null}]}]}}`} {
		if _, err := inspectHookTrust("/hooks.json", []byte(body), nil, "linux"); err == nil {
			t.Errorf("runtime-invalid hooks accepted: %s", body)
		}
	}
}

// A trusted hook the user wrote keeps its position, and so its trust,
// when sync adds its own hooks to the same event (#1858).
func TestEmit_HookTrustKeepsTheUsersTrustedHook(t *testing.T) {
	testutil.TempCwd(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	if err := os.MkdirAll(".codex", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".codex/hooks.json", []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"./mine.sh"}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	collector, _ := captureNotes()
	entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "guard"}}
	if err := New().Emit(emit.NewSession(collector), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".codex/hooks.json")
	if err != nil {
		t.Fatal(err)
	}
	if i, j := strings.Index(string(data), "./mine.sh"), strings.Index(string(data), "guard"); i < 0 || j < 0 || i > j {
		t.Errorf("the user's hook moved after sync's:\n%s", data)
	}
}

func TestHookTrustFinding_StringShortensLongInlineScript(t *testing.T) {
	script := "export X=1; sh -c '" + strings.Repeat("echo padding; ", 600) + "exec agnostic-ai project -- hook memory --target codex'"
	got := HookTrustFinding{Path: ".codex/hooks.json", Event: "SessionStart", Hook: script, Status: "untrusted"}.String()
	if len(got) > 300 {
		t.Errorf("note is %d bytes: %s", len(got), got)
	}
	for _, want := range []string{"export X=1", "hook memory --target codex", "SessionStart", "untrusted", "open /hooks in Codex to review and trust it"} {
		if !strings.Contains(got, want) {
			t.Errorf("note misses %q: %s", want, got)
		}
	}
}

func TestHookTrustFinding_StringNumbersFromZeroLikeDoctorJSON(t *testing.T) {
	got := HookTrustFinding{Path: "h.json", Event: "Stop", Group: 2, Handler: 0, Hook: "x", Status: "untrusted"}.String()
	if !strings.Contains(got, "(group 2, handler 0)") {
		t.Errorf("note: %s", got)
	}
}

func TestHookTrustFinding_StringTellsHandlersApart(t *testing.T) {
	script := "export X=1; sh -c '" + strings.Repeat("echo padding; ", 600) + "exec agnostic-ai project -- hook memory --target codex'"
	seen := map[string]bool{}
	for _, f := range []HookTrustFinding{
		{Path: "h.json", Event: "SessionStart", Group: 0, Handler: 0, Hook: script, Status: "untrusted"},
		{Path: "h.json", Event: "SessionStart", Group: 0, Handler: 1, Hook: script, Status: "untrusted"},
		{Path: "h.json", Event: "SessionStart", Group: 1, Handler: 0, Hook: script, Status: "untrusted"},
	} {
		got := f.String()
		if seen[got] {
			t.Errorf("duplicate note: %s", got)
		}
		seen[got] = true
		if !strings.Contains(got, "doctor --json") {
			t.Errorf("note does not say where the full command is: %s", got)
		}
	}
}

// Codex's hook identity carries `onFailure` when the hook sets it, "continue"
// included, and leaves it out when absent (codex-rs/hooks/src/engine/discovery.rs).
func TestNormalizeTrustHandler_OnFailure(t *testing.T) {
	for _, handler := range []map[string]any{
		{"type": "command", "command": "guard"},
		{"type": "mcp_tool", "server": "s", "tool": "t"},
	} {
		got, _, err := normalizeTrustHandler("PreToolUse", handler, "linux")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := got["onFailure"]; ok {
			t.Errorf("absent onFailure must stay out of the identity: %v", got)
		}
		for _, value := range []string{"block", "continue"} {
			withValue := map[string]any{"onFailure": value}
			maps.Copy(withValue, handler)
			got, _, err := normalizeTrustHandler("PreToolUse", withValue, "linux")
			if err != nil || got["onFailure"] != value {
				t.Errorf("%v onFailure %q: got %v, %v", handler["type"], value, got, err)
			}
		}
		bad := map[string]any{"onFailure": "stop"}
		maps.Copy(bad, handler)
		if _, _, err := normalizeTrustHandler("PreToolUse", bad, "linux"); err == nil {
			t.Errorf("%v: onFailure stop must be rejected", handler["type"])
		}
		bad["onFailure"] = true
		if _, _, err := normalizeTrustHandler("PreToolUse", bad, "linux"); err == nil {
			t.Errorf("%v: non-string onFailure must be rejected", handler["type"])
		}
	}
}

func TestHookTrust_OnFailureChangesTheHash(t *testing.T) {
	plain, _, _ := normalizeTrustHandler("PreToolUse", map[string]any{"type": "command", "command": "guard"}, "linux")
	blocking, _, _ := normalizeTrustHandler("PreToolUse", map[string]any{"type": "command", "command": "guard", "onFailure": "block"}, "linux")
	a, _ := hookTrustHash(plain)
	b, _ := hookTrustHash(blocking)
	if a == b {
		t.Error("onFailure block must change the trust hash")
	}
}

func TestRuntimeHooksPath_LinkedWorktreeReadsTheMainCheckout(t *testing.T) {
	testutil.HideUserGitSettings(t)
	main := t.TempDir()
	testutil.RunGit(t, main, "init", "-q")
	testutil.RunGit(t, main, "commit", "-q", "--allow-empty", "-m", "init")
	realMain, err := filepath.EvalSymlinks(main)
	if err != nil {
		t.Fatal(err)
	}
	worktree := filepath.Join(t.TempDir(), "wt")
	testutil.RunGit(t, main, "worktree", "add", "-q", "--detach", worktree)
	clone := filepath.Join(t.TempDir(), "clone")
	testutil.RunGit(t, main, "clone", "-q", main, clone)
	bare := filepath.Join(t.TempDir(), "bare.git")
	testutil.RunGit(t, main, "clone", "-q", "--bare", main, bare)
	bareWorktree := filepath.Join(t.TempDir(), "bare-wt")
	testutil.RunGit(t, bare, "worktree", "add", "-q", "--detach", bareWorktree)
	// A bare repository named .git looks like a main checkout's Git folder.
	project := t.TempDir()
	testutil.RunGit(t, main, "clone", "-q", "--bare", main, filepath.Join(project, ".git"))
	dotGitWorktree := filepath.Join(project, "main")
	testutil.RunGit(t, filepath.Join(project, ".git"), "worktree", "add", "-q", "--detach", dotGitWorktree)
	submodule := filepath.Join(t.TempDir(), "super")
	testutil.RunGit(t, main, "clone", "-q", main, submodule)
	testutil.RunGit(t, submodule, "-c", "protocol.file.allow=always", "submodule", "add", "-q", main, "sub")
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: "+filepath.Join(broken, "missing")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(".codex", "hooks.json")
	cases := []struct{ name, path, want string }{
		{"linked worktree", filepath.Join(worktree, hooks), filepath.Join(realMain, hooks)},
		{"linked worktree folder", filepath.Join(worktree, "app", hooks), filepath.Join(realMain, "app", hooks)},
		{"main checkout", filepath.Join(main, hooks), filepath.Join(main, hooks)},
		{"separate clone", filepath.Join(clone, hooks), filepath.Join(clone, hooks)},
		{"bare repository worktree", filepath.Join(bareWorktree, hooks), filepath.Join(bareWorktree, hooks)},
		{"worktree of a bare repository named .git", filepath.Join(dotGitWorktree, hooks), filepath.Join(dotGitWorktree, hooks)},
		{"submodule", filepath.Join(submodule, "sub", hooks), filepath.Join(submodule, "sub", hooks)},
		{"Git lookup failure", filepath.Join(broken, hooks), filepath.Join(broken, hooks)},
		{"outside Git", filepath.Join(t.TempDir(), hooks), ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			want := test.want
			if want == "" {
				want = test.path
			}
			if got := RuntimeHooksPath(test.path); got != want {
				t.Errorf("RuntimeHooksPath(%s) = %s, want %s", test.path, got, want)
			}
		})
	}
}
