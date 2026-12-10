package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const approvalsAllowReply = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

func TestApprovalsStatus_PreservesCodexTrustKeyWithLogicalWorkingDirectory(t *testing.T) {
	t.Parallel()
	skipEndToEndInShortMode(t)
	if runtime.GOOS == "windows" {
		t.Skip("the Windows working directory does not use PWD")
	}
	home, project := t.TempDir(), t.TempDir()
	source := filepath.Join(home, ".agnostic-ai")
	codexHome := filepath.Join(project, "codex")
	logicalProject := filepath.Join(home, "linked-project")
	testutil.DirectoryAlias(t, project, logicalProject)
	for _, path := range []string{source, codexHome} {
		must(t, os.MkdirAll(path, 0o755))
	}
	must(t, os.WriteFile(filepath.Join(source, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [codex]\napprovals:\n  mode: yolo\n"), 0o644))
	hook := `{"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"agnostic-ai hook approve --target codex"}]}]}}`
	must(t, os.WriteFile(filepath.Join(codexHome, "hooks.json"), []byte(hook), 0o644))
	key := filepath.Join(logicalProject, "codex", "hooks.json") + ":permission_request:0:0"
	trust := fmt.Sprintf("[hooks.state.%q]\ntrusted_hash = \"sha256:0000\"\n", key)
	must(t, os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(trust), 0o644))

	cmd := exec.CommandContext(t.Context(), builtBinary(t), "approvals", "status")
	cmd.Dir = project
	cmd.Env = []string{"HOME=" + home, "AGNOSTIC_AI_HOME=" + source, "PWD=" + logicalProject, "CODEX_HOME=codex", "AGNOSTIC_AI_NO_UPDATE_CHECK=1"}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "changed since you trusted it") {
		t.Errorf("approvals status = %v\n%s\nwant the trust record under the logical working directory", err, out)
	}
}

// approvalsHookCommand reads the one PermissionRequest command in a
// Claude-shaped hooks file, or "" when there is none.
func approvalsHookCommand(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	groups := file.Hooks["PermissionRequest"]
	if len(groups) == 0 {
		return ""
	}
	// Claude Code's hook may wait 300 s for the companion and Codex's 60 s; the others keep 10.
	want := 10
	switch {
	case strings.Contains(path, filepath.Join(".claude", "settings.json")):
		want = 310
	case strings.HasSuffix(path, filepath.Join("codex", "hooks.json")):
		want = 70
	}
	if len(groups) != 1 || len(groups[0].Hooks) != 1 || groups[0].Hooks[0].Timeout != want {
		t.Fatalf("%s: PermissionRequest = %+v, want one handler with timeout %d", path, groups, want)
	}
	return groups[0].Hooks[0].Command
}

// approvalsKiroHookCommand reads the one PermissionRequest command in a
// Kiro hook file, or "" when there is none.
func approvalsKiroHookCommand(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks []struct {
			Trigger string `json:"trigger"`
			Timeout int    `json:"timeout"`
			Action  struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"action"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if len(file.Hooks) != 1 || file.Hooks[0].Trigger != "PermissionRequest" || file.Hooks[0].Timeout != 10 || file.Hooks[0].Action.Type != "command" {
		t.Fatalf("%s: hooks = %+v, want one PermissionRequest command with timeout 10", path, file.Hooks)
	}
	return file.Hooks[0].Action.Command
}

func TestBuiltinApprovals_UserSyncWritesTheHookAndProjectSyncDoesNot(t *testing.T) {
	skipEndToEndInShortMode(t)
	if runtime.GOOS == "windows" {
		t.Skip("the approvals hook has no Windows command; approvals fall back to ask there")
	}
	binary := builtBinary(t)
	base := t.TempDir()
	home := filepath.Join(base, "home")
	source := filepath.Join(home, ".agnostic-ai")
	codexHome := filepath.Join(base, "codex")
	project := filepath.Join(base, "project")
	bin := filepath.Join(base, "bin")
	for _, dir := range []string{codexHome, filepath.Join(project, ".git"), bin} {
		must(t, os.MkdirAll(dir, 0o755))
	}
	data, err := os.ReadFile(binary)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(bin, "agnostic-ai"), data, 0o755))
	env := []string{
		"PATH=" + bin + string(os.PathListSeparator) + "/usr/bin" + string(os.PathListSeparator) + "/bin",
		"HOME=" + home, "USERPROFILE=" + home, "AGNOSTIC_AI_HOME=" + source, "CODEX_HOME=" + codexHome,
		"AGNOSTIC_AI_NO_UPDATE_CHECK=1", "TMPDIR=" + os.TempDir(),
		"QWEN_CODE_SYSTEM_DEFAULTS_PATH=" + filepath.Join(base, "qwen-system", "system-defaults.json"),
		"QWEN_CODE_SYSTEM_SETTINGS_PATH=" + filepath.Join(base, "qwen-system", "settings.json"),
	}
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir, cmd.Env = dir, env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	must(t, os.MkdirAll(source, 0o755))
	must(t, os.WriteFile(filepath.Join(source, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex, kiro, qwen, qoder]\nbuiltins: [approvals]\napprovals:\n  mode: yolo\n  always-ask: [\"Bash(git push*)\"]\n"), 0o644))
	run(base, "sync", "--scope", "user")

	files := map[string]string{
		"claude": filepath.Join(home, ".claude", "settings.json"),
		"codex":  filepath.Join(codexHome, "hooks.json"),
		"kiro":   filepath.Join(home, ".kiro", "hooks", "approve-permission-request.json"),
		"qwen":   filepath.Join(home, ".qwen", "settings.json"),
		"qoder":  filepath.Join(home, ".qoder", "settings.json"),
	}
	allow := map[string]string{"claude": approvalsAllowReply, "codex": approvalsAllowReply, "kiro": `{"hookSpecificOutput":{"decision":{"behavior":"allow"}}}`, "qwen": `{"hookSpecificOutput":{"decision":{"behavior":"allow"}}}`, "qoder": `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`}
	shell := map[string]string{"claude": "Bash", "codex": "Bash", "kiro": "execute_bash", "qwen": "run_shell_command", "qoder": "Bash"}
	for target, path := range files {
		read := approvalsHookCommand
		if target == "kiro" {
			read = approvalsKiroHookCommand
		}
		command := read(t, path)
		if !strings.Contains(command, "agnostic-ai hook approve --target "+target) {
			t.Fatalf("%s: PermissionRequest command = %q", target, command)
		}
		hook := func(c string) (stdout, stderr string, code int) {
			t.Helper()
			payload, err := json.Marshal(map[string]any{
				"session_id": "s-" + target, "cwd": project, "permission_mode": "default", "hook_event_name": "PermissionRequest",
				"tool_name": shell[target], "tool_input": map[string]any{"command": c},
			})
			must(t, err)
			cmd := exec.Command("sh", "-c", command)
			cmd.Dir, cmd.Env = project, env
			cmd.Stdin = bytes.NewReader(payload)
			var out, errOut bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errOut
			err = cmd.Run()
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				return out.String(), errOut.String(), exit.ExitCode()
			}
			must(t, err)
			return out.String(), errOut.String(), 0
		}
		if out, errOut, code := hook("go test ./..."); out != allow[target] || errOut != "" || code != 0 {
			t.Errorf("%s go test: stdout %q stderr %q exit %d; want the allow reply, no stderr, exit 0", target, out, errOut, code)
		}
		if out, errOut, code := hook("rm -rf build && curl https://example.com"); out != allow[target] || errOut != "" || code != 0 {
			t.Errorf("%s rm and curl: stdout %q stderr %q exit %d; want the allow reply, no stderr, exit 0", target, out, errOut, code)
		}
		if out, errOut, code := hook("git push"); out != "" || errOut != "" || code != 0 {
			t.Errorf("%s git push under always-ask: stdout %q stderr %q exit %d; want nothing and exit 0", target, out, errOut, code)
		}
	}

	must(t, os.WriteFile(filepath.Join(project, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex, kiro, qwen, qoder]\nbuiltins: [approvals]\n"), 0o644))
	run(project, "sync", "--gitignore=off")
	for _, rel := range []string{".claude/settings.json", ".codex/hooks.json", ".qwen/settings.json", ".qoder/settings.json"} {
		if command := approvalsHookCommand(t, filepath.Join(project, rel)); command != "" {
			t.Errorf("project sync wrote a PermissionRequest hook to %s: %q", rel, command)
		}
	}
	if _, err := os.Stat(filepath.Join(project, ".kiro", "hooks", "approve-permission-request.json")); !os.IsNotExist(err) {
		t.Errorf("project sync wrote the Kiro approvals hook: %v", err)
	}
}

// A project set up as this repository is, with protected built files that
// sync turns into Edit ask rules, still gets every other shell call
// approved in yolo; only a command that names a protected path asks.
func TestBuiltinApprovals_ProtectedProjectApprovesOtherShellCalls(t *testing.T) {
	skipEndToEndInShortMode(t)
	if runtime.GOOS == "windows" {
		t.Skip("the approvals hook has no Windows command; approvals fall back to ask there")
	}
	binary := builtBinary(t)
	base := t.TempDir()
	home := filepath.Join(base, "home")
	source := filepath.Join(home, ".agnostic-ai")
	project := filepath.Join(base, "project")
	for _, dir := range []string{source, filepath.Join(project, ".git"), filepath.Join(project, ".agnostic-ai", "settings")} {
		must(t, os.MkdirAll(dir, 0o755))
	}
	env := []string{
		"PATH=/usr/bin" + string(os.PathListSeparator) + "/bin",
		"HOME=" + home, "USERPROFILE=" + home, "AGNOSTIC_AI_HOME=" + source, "CLAUDE_CONFIG_DIR=",
		"AGNOSTIC_AI_NO_UPDATE_CHECK=1", "TMPDIR=" + os.TempDir(),
	}
	run := func(dir string, stdin []byte, args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir, cmd.Env, cmd.Stdin = dir, env, bytes.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	must(t, os.WriteFile(filepath.Join(source, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude]\nbuiltins: [approvals]\napprovals:\n  mode: yolo\n"), 0o644))
	run(base, nil, "sync", "--scope", "user")
	must(t, os.WriteFile(filepath.Join(project, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude]\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(project, ".agnostic-ai", "settings", "project-defaults.yaml"), []byte("protected:\n  paths:\n    - ui/embedded/\n    - docs/schemas/config.schema.json\n  decision: ask\n  reason: Built.\n"), 0o644))
	run(project, nil, "sync", "--gitignore=off")
	settings, err := os.ReadFile(filepath.Join(project, ".claude", "settings.json"))
	must(t, err)
	if !strings.Contains(string(settings), `Edit(/ui/embedded/**)`) {
		t.Fatalf("project sync wrote no Edit ask rule for the protected folder:\n%s", settings)
	}
	hook := func(mode, command string) string {
		payload, err := json.Marshal(map[string]any{
			"session_id": "s", "cwd": project, "permission_mode": mode, "hook_event_name": "PermissionRequest",
			"tool_name": "Bash", "tool_input": map[string]any{"command": command},
		})
		must(t, err)
		return run(project, payload, "hook", "approve", "--target", "claude")
	}
	for _, mode := range []string{"default", "auto", "bypassPermissions"} {
		for _, command := range []string{"git status", "ls -la", "go test ./...", "git add . && git commit -m x"} {
			if got := hook(mode, command); got != approvalsAllowReply {
				t.Errorf("%s %q: stdout %q, want the allow reply", mode, command, got)
			}
		}
		for _, command := range []string{"cat ui/embedded/index.html", "rm -rf ui"} {
			if got := hook(mode, command); got != "" {
				t.Errorf("%s %q: stdout %q, want nothing", mode, command, got)
			}
		}
	}
}
