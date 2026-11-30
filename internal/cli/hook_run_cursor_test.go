package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const cursorGuardScript = `#!/bin/sh
payload=$(cat)
case "$payload" in
  *'rm -rf'*) echo "no recursive delete" >&2; exit 2 ;;
esac
echo '{"permission":"allow"}'
`

// cursorProject syncs a claude+cursor project with one Cursor hook spec
// whose command is hook.
func cursorProject(t *testing.T, hook string) {
	t.Helper()
	cursorProjectWithScript(t, hook, cursorGuardScript)
}

func cursorProjectWithScript(t *testing.T, hook, body string) {
	t.Helper()
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	script := filepath.Join(dir, ".agnostic-ai", "scripts", "protect-files.sh")
	writeFile(t, script, body)
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "protect-files.yaml"), hook)
	mustSync(t)
}

func TestHookRun_CursorRunsOnAssumptionsAndCountsOnlyWhenAsked(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\ncommand: .agnostic-ai/scripts/protect-files.sh\n")

	out, err := runHookRun(t, "protect-files", "--bash", "rm -rf /", "--expect", "block")
	for _, want := range []string{
		"cursor: block (exit 2", "(assumed: shell, timeout)",
		"assumed shell: sh -c", "assumed timeout: 30s", "docs: https://cursor.com/docs/hooks",
		"claude: not run (claude has no beforeShellExecution event)",
		"0 checked, 1 assumed (not counted; --include-assumed to count)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "--expect checks nothing, since it ran only where hook run assumes part of the contract (cursor: block); pass --include-assumed") {
		t.Errorf("an uncounted run must not pass a check silently: %v", err)
	}
	if _, err := runHookRun(t, "protect-files", "--bash", "rm -rf /"); err != nil {
		t.Errorf("without --expect, assumed results do not gate: %v", err)
	}
	if strings.Contains(out, "warning:") {
		t.Errorf("a fresh sync warns:\n%s", out)
	}

	out, err = runHookRun(t, "protect-files", "--bash", "rm -rf /", "--expect", "block", "--include-assumed")
	if err != nil || !strings.Contains(out, "1 checked, 1 assumed (counted)") {
		t.Errorf("--include-assumed must count cursor: %v\n%s", err, out)
	}

	out, err = runHookRun(t, "protect-files", "--bash", "rm -rf /", "--expect", "allow", "--include-assumed")
	if err == nil || !strings.Contains(err.Error(), "expected allow, got cursor block") {
		t.Errorf("a counted cursor result must fail --expect: %v\n%s", err, out)
	}

	out, _ = runHookRun(t, "protect-files", "--bash", "rm -rf /", "--expect", "allow")
	if !strings.Contains(out, "warning: assumed result block differs from allow and is not counted") {
		t.Errorf("an uncounted disagreement must warn:\n%s", out)
	}
}

func TestHookRun_CursorSkipsAnInlineShellCommand(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\ncommand: 'cat | grep -q rm && exit 2'\n")

	out, _ := runHookRun(t, "protect-files", "--bash", "rm -rf /")
	if !strings.Contains(out, "cursor: not run (Cursor does not document its shell; use a script path)") {
		t.Errorf("output = %s", out)
	}
}

func TestHookRun_CursorJSONListsAssumptions(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\ntimeout: 5\ncommand: .agnostic-ai/scripts/protect-files.sh\n")

	out, _ := runHookRun(t, "protect-files", "--bash", "ls", "--format", "json")
	var report struct {
		Targets []struct {
			Target      string `json:"target"`
			Decision    string `json:"decision"`
			Counted     bool   `json:"counted"`
			Assumptions []struct {
				Item, Value, Reason string
			} `json:"assumptions"`
		} `json:"targets"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	for _, r := range report.Targets {
		if r.Target != "cursor" {
			continue
		}
		if r.Decision != "allow" || r.Counted || len(r.Assumptions) != 1 || r.Assumptions[0].Item != "shell" || r.Assumptions[0].Value != "sh -c" || r.Assumptions[0].Reason == "" {
			t.Errorf("cursor = %+v; want allow, not counted, one shell assumption (the spec sets a timeout)", r)
		}
		return
	}
	t.Fatalf("no cursor result:\n%s", out)
}

func TestHookRun_CursorMatcherThatDoesNotFireAssumesNothing(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\nmatcher: curl\ncommand: 'cat | grep curl'\n")

	out, err := runHookRun(t, "protect-files", "--bash", "ls")
	if err != nil || !strings.Contains(out, `cursor: allow (not run: matcher "curl" does not match ls)`) || strings.Contains(out, "assumed") {
		t.Errorf("a matcher that does not fire runs nothing and assumes nothing: %v\n%s", err, out)
	}
}

func TestHookRun_CursorExpectErrorNamesTheAssumedDecision(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProjectWithScript(t, "name: protect-files\nevent: beforeShellExecution\ncommand: .agnostic-ai/scripts/protect-files.sh\n", "#!/bin/sh\nexit 1\n")

	_, err := runHookRun(t, "protect-files", "--bash", "ls", "--expect", "allow")
	if err == nil || !strings.Contains(err.Error(), "(cursor: error)") {
		t.Errorf("the error must show the assumed run failed: %v", err)
	}
}

func TestHookRun_CursorRunsAnExecFormHook(t *testing.T) {
	skipWithoutPOSIXShell(t)
	script := "#!/bin/sh\ncat >/dev/null\n[ \"$1\" = --strict ] && [ \"$2\" = 'a b' ] || exit 1\necho '{\"permission\":\"allow\"}'\n"
	cursorProjectWithScript(t, "name: protect-files\nevent: beforeShellExecution\ncommand: .agnostic-ai/scripts/protect-files.sh\nargs: [--strict, 'a b']\n", script)

	out, err := runHookRun(t, "protect-files", "--bash", "ls", "--include-assumed")
	if err != nil || !strings.Contains(out, "cursor: allow (exit 0") || !strings.Contains(out, "'--strict' 'a b'") {
		t.Errorf("sync's quoted args must run under the assumed shell: %v\n%s", err, out)
	}
}

func TestHookRun_CursorSessionStartIsNotJudged(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProjectWithScript(t, "name: protect-files\nevent: sessionStart\ncommand: .agnostic-ai/scripts/protect-files.sh\n", "#!/bin/sh\nexit 1\n")

	out, err := runHookRun(t, "protect-files", "--include-assumed")
	if err != nil || !strings.Contains(out, "cursor: not judged (exit 1") || !strings.Contains(out, "note: cursor runs sessionStart fire-and-forget") {
		t.Errorf("sessionStart is fire-and-forget on Cursor: %v\n%s", err, out)
	}
}

func TestHookRun_CursorNamesTheSpecOnABadField(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\ntimeout: \"30\"\ncommand: .agnostic-ai/scripts/protect-files.sh\n")

	_, err := runHookRun(t, "protect-files", "--bash", "ls")
	if err == nil || !strings.Contains(err.Error(), filepath.Join(".agnostic-ai", "hooks", "protect-files.yaml")) {
		t.Errorf("the error must name the hook spec: %v", err)
	}
}

// An input a target's event cannot take is a flag mistake with the flag
// error code and a fix line, named after the target: a Cursor shell hook
// run with no --bash, and a Windsurf prompt hook run with no --prompt.
func TestHookRun_TargetInputMistakeCarriesTheFlagErrorCode(t *testing.T) {
	for _, tc := range []struct {
		name, targets, hook string
		args                []string
		want                string
	}{
		{"cursor", "[claude, cursor]", "name: protect-files\nevent: beforeShellExecution\ncommand: 'true'\n", nil, "cursor: beforeShellExecution needs --bash"},
		{"windsurf", "[windsurf]", "name: protect-files\nevent: UserPromptSubmit\ncommand: 'true'\n", nil, "windsurf: UserPromptSubmit needs --prompt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: "+tc.targets+"\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "protect-files.yaml"), tc.hook)
			mustSync(t)

			_, err := runHookRun(t, append([]string{"protect-files"}, tc.args...)...)

			if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %s naming %q", err, errs.CodeFlagConflict, tc.want)
			}
			if text := ErrorText(err); !strings.Contains(text, "\n  fix: ") {
				t.Errorf("ErrorText has no fix line:\n%s", text)
			}
		})
	}
}

// --prompt "" is a prompt: Cursor's beforeSubmitPrompt runs its handler
// with it rather than asking for --prompt.
func TestHookRun_CursorPromptHookTakesAnEmptyPrompt(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProject(t, "name: protect-files\nevent: beforeSubmitPrompt\ncommand: .agnostic-ai/scripts/protect-files.sh\n")

	out, err := runHookRun(t, "protect-files", "--target", "cursor", "--prompt", "")

	if err != nil {
		t.Fatalf("an empty prompt did not reach the handler: %v\n%s", err, out)
	}
	if !strings.Contains(out, "cursor: allow") {
		t.Errorf("the handler did not run:\n%s", out)
	}
}

// A session start takes no prompt. Every target refuses --prompt "" for
// it, Cursor too, and since every payload is checked before any handler
// starts, Cursor's handler does not run when Claude refuses the input.
func TestHookRun_APromptOnASessionStartRunsNoHandler(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for _, args := range [][]string{
		{"start", "--prompt", ""},
		{"start", "--prompt", "", "--target", "cursor"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := testutil.TempCwd(t)
			marker := filepath.Join(dir, "ran")
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, claude]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "start.yaml"), "name: start\nevent: SessionStart\nx-cursor:\n  event: sessionStart\ncommand: touch "+marker+"\n")
			mustSync(t)

			_, err := runHookRun(t, args...)

			if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "--prompt") {
				t.Errorf("err = %v, want %s naming --prompt", err, errs.CodeFlagConflict)
			}
			if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
				t.Errorf("a handler ran although the input was refused: %v", statErr)
			}
		})
	}
}

// A --payload whose command is a number cannot be tested by a Cursor
// shell matcher, so the run stops with the flag error code and no
// handler starts, rather than running the hook unfiltered.
func TestHookRun_CursorMatcherOnANumericCommandIsAFlagError(t *testing.T) {
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\nmatcher: ^git\ncommand: 'touch ran'\n")
	payload := filepath.Join(t.TempDir(), "payload.json")
	writeFile(t, payload, `{"hook_event_name":"beforeShellExecution","command":42}`)

	_, err := runHookRun(t, "protect-files", "--payload", payload)

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "--payload command is a number") {
		t.Errorf("err = %v, want %s naming the command field", err, errs.CodeFlagConflict)
	}
	if _, statErr := os.Stat("ran"); !os.IsNotExist(statErr) {
		t.Errorf("a handler ran for a payload the matcher cannot test: %v", statErr)
	}
}

// An empty command is still tested by the matcher, so ^git does not
// fire on it and the handler does not run.
func TestHookRun_CursorMatcherOnAnEmptyCommandDoesNotFire(t *testing.T) {
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\nmatcher: ^git\ncommand: 'touch ran'\n")
	payload := filepath.Join(t.TempDir(), "payload.json")
	writeFile(t, payload, `{"hook_event_name":"beforeShellExecution","command":""}`)

	out, err := runHookRun(t, "protect-files", "--payload", payload)

	if err != nil || !strings.Contains(out, `matcher "^git" does not match`) {
		t.Errorf("want the matcher to miss: %v\n%s", err, out)
	}
	if _, statErr := os.Stat("ran"); !os.IsNotExist(statErr) {
		t.Errorf("a handler ran for an empty command ^git does not match: %v", statErr)
	}
}

// A selective matcher needs the field it tests, even one that would
// match an empty value, so a payload without the command is a flag
// mistake and no handler runs.
func TestHookRun_CursorSelectiveMatcherWithoutTheCommandIsAFlagError(t *testing.T) {
	cursorProject(t, "name: protect-files\nevent: beforeShellExecution\nmatcher: ^[^;]*$\ncommand: 'touch ran'\n")
	payload := filepath.Join(t.TempDir(), "payload.json")
	writeFile(t, payload, `{}`)

	_, err := runHookRun(t, "protect-files", "--payload", payload)

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "command") {
		t.Errorf("err = %v, want %s naming the command field", err, errs.CodeFlagConflict)
	}
	if _, statErr := os.Stat("ran"); !os.IsNotExist(statErr) {
		t.Errorf("a handler ran without the command its matcher tests: %v", statErr)
	}
}
