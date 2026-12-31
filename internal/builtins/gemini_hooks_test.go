package builtins_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/builtins"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const (
	geminiHookOpen  = "echo '\n"
	geminiHookClose = "\n#' | sh -c \"read -r hook_transport; exec sh -s\""
)

func geminiCommand(t *testing.T, builtin string) string {
	t.Helper()
	cacheForTest(t)
	root, cleanup, err := builtins.Materialize(builtin)
	if err != nil {
		t.Fatalf("materialize %s: %v", builtin, err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup %s: %v", root, err)
		}
	})
	bundle, err := spec.LoadLayered([]spec.Layer{{Name: "builtin", Root: root, Sources: config.Sources{Hooks: "hooks"}}})
	if err != nil {
		t.Fatalf("load builtin layer: %v", err)
	}
	for _, hook := range bundle.Hooks {
		if hook.Name != builtin+"-session-start" {
			continue
		}
		override, _ := hook.Meta["x-gemini"].(map[string]any)
		command, _ := override["command"].(string)
		return command
	}
	t.Fatalf("no %s-session-start hook", builtin)
	return ""
}

// geminiHookProject returns a project in a path with a space whose own
// agnostic-ai is a stub with the given body, and a folder below it.
func geminiHookProject(t *testing.T, stub string) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "my project")
	below := filepath.Join(root, "below")
	bin := filepath.Join(root, "node_modules", ".bin")
	for _, dir := range []string{below, bin} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "agnostic-ai"), []byte("#!/bin/sh\n"+stub), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, below
}

func runGeminiHook(t *testing.T, cmd *exec.Cmd) (string, string, int) {
	t.Helper()
	var stdout, stderr strings.Builder
	cmd.Stdin = strings.NewReader(`{"hook_event_name":"SessionStart","source":"startup"}`)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

type geminiHookCase struct {
	name, builtin, stub string
	stdout, stderr      string
	code                int
}

func geminiHookCases() []geminiHookCase {
	const reports = `echo "out $*"; echo "err $*" >&2; `
	const noProject = `[ "$2" = --help ] && exit 2; exit 0`
	return []geminiHookCase{
		{
			name: "memory", builtin: "memory", stub: `[ "$2" = --help ] && exit 0; ` + reports + "exit 3",
			stdout: "out project -- hook memory --target gemini\n",
			stderr: "err project -- hook memory --target gemini\n",
			code:   3,
		},
		{
			name: "memory with an old binary", builtin: "memory", stub: noProject,
			stderr: "agnostic-ai: this version has no project command; upgrade to 0.83.0 or newer\n",
			code:   1,
		},
		{
			name: "autosync", builtin: "autosync", stub: `[ "$2" = --help ] && exit 0; ` + reports + "exit 3",
			stderr: "err project -- hook autosync --target gemini\n",
		},
		{name: "autosync with an old binary", builtin: "autosync", stub: noProject},
	}
}

// Windows PowerShell 5.1 drops double quotes inside an argument for
// another program, so the script must reach sh on stdin, as one line that
// no child reading stdin can cut.
func TestGeminiHooks_SendTheScriptOnStdin(t *testing.T) {
	for _, builtin := range []string{"memory", "autosync"} {
		command := geminiCommand(t, builtin)
		script, ok := strings.CutPrefix(command, geminiHookOpen)
		if ok {
			script, ok = strings.CutSuffix(script, geminiHookClose)
		}
		if !ok {
			t.Errorf("%s command does not send its script on stdin:\n%s", builtin, command)
			continue
		}
		if strings.ContainsAny(script, "'\\\r\n") {
			t.Errorf("%s script has a quote, backslash or line break:\n%s", builtin, script)
		}
		for _, r := range script {
			if r > 127 {
				t.Errorf("%s script is not ASCII: %q", builtin, r)
				break
			}
		}
	}
}

func TestGeminiHooks_KeepOutputAndExitCodeInBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not on PATH")
	}
	for _, tc := range geminiHookCases() {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("PowerShell runs the hook on Windows")
			}
			root, below := geminiHookProject(t, tc.stub)
			cmd := exec.Command(bash, "-c", geminiCommand(t, tc.builtin))
			cmd.Dir = below
			cmd.Env = append(os.Environ(), "GEMINI_PROJECT_DIR="+root)
			stdout, stderr, code := runGeminiHook(t, cmd)
			if stdout != tc.stdout || stderr != tc.stderr || code != tc.code {
				t.Errorf("got %q, %q, %d; want %q, %q, %d", stdout, stderr, code, tc.stdout, tc.stderr, tc.code)
			}
		})
	}
}
