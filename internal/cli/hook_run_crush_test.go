package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const crushGuardScript = `#!/bin/sh
payload=$(cat)
case "$payload" in
  *'rm -rf'*) echo "no recursive delete" >&2; exit 2 ;;
  *shutdown*) echo "stop the turn" >&2; exit 49 ;;
esac
`

func crushProject(t *testing.T, hook, script string) {
	t.Helper()
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [crush]\n")
	path := filepath.Join(dir, ".agnostic-ai", "scripts", "guard.sh")
	writeFile(t, path, script)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), hook)
	mustSync(t)
}

func TestHookRun_CrushBlocksHaltsAndPasses(t *testing.T) {
	skipWithoutPOSIXShell(t)
	crushProject(t, "name: guard\nevent: PreToolUse\nmatcher: ^bash$\ncommand: .agnostic-ai/scripts/guard.sh\n", crushGuardScript)

	for _, tc := range []struct {
		bash, expect string
		want         []string
	}{
		{"rm -rf /", "block", []string{"crush: block (exit 2", "event: PreToolUse (bash)", "stderr: no recursive delete"}},
		{"shutdown now", "block", []string{"crush: block (exit 49", "note: halt: Crush ends the whole turn"}},
		{"ls", "allow", []string{"crush: allow (exit 0"}},
	} {
		out, err := runHookRun(t, "guard", "--bash", tc.bash, "--expect", tc.expect)
		if err != nil {
			t.Errorf("%s: %v\n%s", tc.bash, err, out)
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output misses %q:\n%s", tc.bash, want, out)
			}
		}
		if strings.Contains(out, "warning:") || strings.Contains(out, "assumed") {
			t.Errorf("%s: a fresh sync with no Crush builtin warns or assumes:\n%s", tc.bash, out)
		}
	}
}

func TestHookRun_CrushMatcherIsAnUnanchoredRegexOnItsToolName(t *testing.T) {
	skipWithoutPOSIXShell(t)
	crushProject(t, "name: guard\nevent: pre_tool_use\nmatcher: Bash\ncommand: .agnostic-ai/scripts/guard.sh\n", crushGuardScript)

	out, err := runHookRun(t, "guard", "--bash", "rm -rf /")
	if err != nil || !strings.Contains(out, `crush: allow (not run: matcher "Bash" does not match bash)`) {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestHookRun_CrushHookThatCallsJqIsAssumed(t *testing.T) {
	skipWithoutPOSIXShell(t)
	crushProject(t, "name: guard\nevent: PreToolUse\ncommand: 'jq --version >/dev/null 2>&1; exit 2'\n", crushGuardScript)

	out, err := runHookRun(t, "guard", "--bash", "ls", "--format", "json")
	var report struct {
		Targets []struct {
			Target      string                  `json:"target"`
			Decision    string                  `json:"decision"`
			Counted     bool                    `json:"counted"`
			Assumptions []struct{ Item string } `json:"assumptions"`
		} `json:"targets"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &report); jsonErr != nil || len(report.Targets) != 1 {
		t.Fatalf("invalid JSON: %v %v\n%s", jsonErr, err, out)
	}
	got := report.Targets[0]
	if got.Decision != "block" || got.Counted || len(got.Assumptions) != 1 || got.Assumptions[0].Item != "jq" {
		t.Errorf("a hook that runs jq from PATH is assumed and not counted: %+v", got)
	}
}

func TestHookRun_CrushKeepsPreToolUseAliases(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for _, event := range []string{"PreToolUse", "pretooluse", "PRETOOLUSE", "pre_tool_use", "PRE_TOOL_USE", "pRe_tOoL_uSe"} {
		t.Run(event, func(t *testing.T) {
			crushProject(t, "name: guard\nevent: "+event+"\nmatcher: ^bash$\ncommand: .agnostic-ai/scripts/guard.sh\n", crushGuardScript)
			out, err := runHookRun(t, "guard", "--bash", "rm -rf /", "--expect", "block")
			if err != nil || !strings.Contains(out, "crush: block (exit 2") {
				t.Errorf("native alias %s did not reach the diagnostic: %v\n%s", event, err, out)
			}
		})
	}
}

func TestHookRun_CrushLifecycleEventsRemainUnsupported(t *testing.T) {
	crushProject(t, "name: guard\nevent: SessionStart\ncommand: echo should-not-run\n", "exit 0\n")
	out, err := runHookRun(t, "guard", "--bash", "echo audit")
	if err == nil || !strings.Contains(out, "hook run builds only Crush's PreToolUse payload") || strings.Contains(out, "stdout: should-not-run") {
		t.Errorf("lifecycle event should remain outside the diagnostic: %v\n%s", err, out)
	}
}

func TestHookRun_CrushSetsClaudeProjectDir(t *testing.T) {
	crushProject(t, "name: guard\nevent: PreToolUse\ncommand: ./.agnostic-ai/scripts/guard.sh\n", `test "$CLAUDE_PROJECT_DIR" = "$CRUSH_PROJECT_DIR" && test -f "$CLAUDE_PROJECT_DIR/agnostic-ai.yaml" && printf project-dir-ok`)
	t.Setenv("CLAUDE_PROJECT_DIR", "/elsewhere")
	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "allow")
	if err != nil || !strings.Contains(out, "project-dir-ok") {
		t.Errorf("Crush hook cannot use CLAUDE_PROJECT_DIR: %v\n%s", err, out)
	}
}

func TestHookRun_CrushDoesNotCountHostTurtleUtility(t *testing.T) {
	skipWithoutPOSIXShell(t)
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [crush]\nbuiltins: []\n")
	writeFile(t, "crush.json", `{"options":{"coreutils":"turtle"}}`)
	writeFile(t, ".agnostic-ai/hooks/guard.yaml", "name: guard\nevent: PreToolUse\ncommand: cp audit-source audit-copy\n")
	writeFile(t, "audit-source", "fixture\n")
	mustSync(t)
	bin := t.TempDir()
	path := filepath.Join(bin, "cp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf host-path-cp\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := runHookRun(t, "guard", "--bash", "printf fixture", "--format", "json")
	var report struct{ Targets []hookTargetRun }
	if jsonErr := json.Unmarshal([]byte(out), &report); err != nil || jsonErr != nil || len(report.Targets) != 1 {
		t.Fatalf("hook run: %v, JSON: %v\n%s", err, jsonErr, out)
	}
	got := report.Targets[0]
	if got.Decision != "block" || got.Counted || len(got.Assumptions) != 1 || got.Assumptions[0].Item != "coreutils" || !strings.Contains(got.Assumptions[0].Reason, "Turtle") {
		t.Errorf("the host result should be assumed: %+v", got)
	}
	if len(got.Commands) != 1 || got.Commands[0].Stdout != "host-path-cp" {
		t.Errorf("the diagnostic did not run the host fixture: %+v", got.Commands)
	}
}

func TestHookRun_CrushSendsEventAliasAndToolCallID(t *testing.T) {
	crushProject(t, "name: guard\nevent: pre_tool_use\ncommand: 'IFS= read -r payload; printf \"%s\" \"$payload\"'\n", "exit 0\n")
	out, err := runHookRun(t, "guard", "--bash", "printf fixture", "--format", "json")
	var report struct{ Targets []hookTargetRun }
	if jsonErr := json.Unmarshal([]byte(out), &report); err != nil || jsonErr != nil || len(report.Targets) != 1 || len(report.Targets[0].Commands) != 1 {
		t.Fatalf("hook run: %v, JSON: %v\n%s", err, jsonErr, out)
	}
	got := report.Targets[0]
	if !got.Counted {
		t.Errorf("the builtin-only hook should be counted: %+v", got)
	}
	var payload struct {
		Event         string
		HookEventName string `json:"hook_event_name"`
		ToolUseID     string `json:"tool_use_id"`
	}
	body := got.Commands[0].Stdout
	if err := json.Unmarshal([]byte(body), &payload); err != nil || payload.Event != "PreToolUse" || payload.HookEventName != payload.Event || payload.ToolUseID == "" {
		t.Errorf("hook payload lacks the native event alias or tool call ID: %v\n%s", err, body)
	}
}
