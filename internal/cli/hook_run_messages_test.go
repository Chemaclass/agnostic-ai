package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestHookRun_NoHookErrorListsTheHooks(t *testing.T) {
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\ncommand: 'true'\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "audit.yaml"), "name: audit\nevent: Stop\ncommand: 'true'\n")

	_, err := runHookRun(t, "nonesuch", "--bash", "ls")
	if want := "no hook named nonesuch under hooks/; hooks: audit, guard"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestHookRun_PayloadReadErrorNamesTheFileOnce(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\ncommand: 'true'\n")

	_, err := runHookRun(t, "guard", "--payload", "nope.json")
	if err == nil || strings.Count(err.Error(), "nope.json") != 1 || !strings.HasPrefix(err.Error(), "[AAI-302] read --payload: open nope.json: ") {
		t.Errorf("err = %v", err)
	}
}

func TestHookRun_FlagErrorsNameNoTarget(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\ncommand: 'true'\n")
	mustSync(t)

	for want, args := range map[string][]string{
		"[AAI-302] PreToolUse needs --edit <path>, --bash <command>, or --payload <file>": {"guard"},
		"[AAI-302] --edit and --bash are mutually exclusive":                              {"guard", "--bash", "ls", "--edit", "x"},
	} {
		if _, err := runHookRun(t, args...); err == nil || err.Error() != want {
			t.Errorf("%v: err = %v, want %q", args, err, want)
		}
	}
	// A flag mistake that belongs to one target keeps its name.
	if _, err := runHookRun(t, "guard", "--target", "codex", "--prompt", "hi"); err == nil || !strings.HasPrefix(err.Error(), "[AAI-302] codex: ") {
		t.Errorf("a target's own error must name it: %v", err)
	}
}

func TestHookRun_UnknownTargetNameSaysSo(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\ncommand: 'true'\n")

	_, err := runHookRun(t, "guard", "--bash", "ls", "--target", "nonesuch")
	if err == nil || !strings.Contains(err.Error(), "unknown target: nonesuch") || strings.Contains(err.Error(), "does not reach") {
		t.Errorf("err = %v", err)
	}
	// A real target the hook does not reach keeps main's message.
	if _, err := runHookRun(t, "guard", "--bash", "ls", "--target", "gemini"); err == nil || err.Error() != "[AAI-302] hook guard does not reach gemini; it reaches claude, codex, cursor" {
		t.Errorf("err = %v", err)
	}
}

// A project may configure an external adapter this machine lacks. A
// filter that names it reports it as not run, as a run with no filter
// does.
func TestHookRun_TargetFilterAcceptsAConfiguredExternalAdapter(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := testutil.TempCwd(t)
	t.Setenv("PATH", "/usr/bin:/bin")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, acme]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")

	unfiltered, err := runHookRun(t, "guard", "--bash", "ls", "--json")
	if err != nil {
		t.Fatalf("no filter: %v\n%s", err, unfiltered)
	}
	out, err := runHookRun(t, "guard", "--bash", "ls", "--json", "--target", "claude,acme")
	if err != nil {
		t.Fatalf("filter: %v\n%s", err, out)
	}
	for _, want := range []string{`"target": "claude"`, `"decision": "block"`, `"target": "acme"`, `"reason": "hook run builds no acme payload"`} {
		if !strings.Contains(out, want) || !strings.Contains(unfiltered, want) {
			t.Errorf("a result misses %s:\n%s\n%s", want, unfiltered, out)
		}
	}
}

// Cursor builds its payloads apart from the shared input check, so the
// conflict is caught before any target runs.
func TestHookRun_EditWithBashIsRejectedBeforeACursorHookRuns(t *testing.T) {
	skipWithoutPOSIXShell(t)
	cursorProjectWithScript(t, "name: protect-files\nevent: beforeShellExecution\ncommand: .agnostic-ai/scripts/protect-files.sh\n",
		"#!/bin/sh\ncat >/dev/null\ntouch ran.marker\necho '{\"permission\":\"allow\"}'\n")

	for _, args := range [][]string{
		{"protect-files", "--bash", "ls", "--edit", "x", "--target", "cursor", "--include-assumed"},
		{"protect-files", "--bash", "ls", "--edit", "x", "--json"},
	} {
		out, err := runHookRun(t, args...)
		if err == nil || err.Error() != "[AAI-302] --edit and --bash are mutually exclusive" {
			t.Errorf("%v: err = %v\n%s", args, err, out)
		}
	}
	if _, err := os.Stat("ran.marker"); err == nil {
		t.Error("the hook command ran")
	}
	// One flag still runs the hook.
	if out, err := runHookRun(t, "protect-files", "--bash", "ls", "--target", "cursor"); err != nil || !strings.Contains(out, "cursor: allow (exit 0") {
		t.Errorf("err = %v\n%s", err, out)
	}
	if _, err := os.Stat("ran.marker"); err != nil {
		t.Errorf("the hook command must run with one flag: %v", err)
	}
}

// --payload replaces the built inputs, so --prompt "" beside it is a
// conflict too, refused before the payload file is read.
func TestHookRun_PayloadWithAnEmptyPromptIsAFlagError(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: UserPromptSubmit\ncommand: 'true'\n")

	_, err := runHookRun(t, "guard", "--payload", "missing.json", "--prompt", "")

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "--payload replaces --edit, --bash, and --prompt") {
		t.Errorf("err = %v, want the conflict before missing.json is read", err)
	}
}

// A --target the hook does not reach, and a --payload that names no file
// or no JSON object, are flag mistakes with the code and fix line.
func TestHookRun_TargetAndPayloadMistakesCarryTheFlagErrorCode(t *testing.T) {
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\ntarget: claude\ncommand: 'true'\n")
	writeFile(t, filepath.Join(dir, "list.json"), "[]")
	for _, args := range [][]string{
		{"guard", "--bash", "ls", "--target", "codex"},
		{"guard", "--payload", "missing.json"},
		{"guard", "--payload", "list.json"},
	} {
		_, err := runHookRun(t, args...)
		if errs.CodeOf(err) != errs.CodeFlagConflict {
			t.Errorf("%v: err = %v, want %s", args, err, errs.CodeFlagConflict)
		}
		if text := ErrorText(err); !strings.Contains(text, "\n  fix: ") {
			t.Errorf("%v: ErrorText has no fix line:\n%s", args, text)
		}
	}
}

// A --payload whose tool_input is no object cannot be read for `if`:
// that is an input mistake, with the flag error code and the JSON cause.
// A rule that does not parse is the spec's fault and stays uncoded.
func TestHookRun_IfPayloadMistakeIsCodedAndABrokenRuleIsNot(t *testing.T) {
	for _, target := range []string{"claude", "qoder"} {
		t.Run(target, func(t *testing.T) {
			for _, tc := range []struct {
				name, rule, body string
				coded            bool
			}{
				{"bad payload", "Bash(git *)", `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":[]}`, true},
				{"broken rule", "Bash(git *", `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"git push"}}`, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\nif: '"+tc.rule+"'\ncommand: git\nargs: [--version]\n")
					writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
					payload := filepath.Join(dir, "payload.json")
					writeFile(t, payload, tc.body)

					_, err := runHookRun(t, "guard", "--target", target, "--payload", payload)

					if err == nil {
						t.Fatal("want an error")
					}
					if got := errs.CodeOf(err) == errs.CodeFlagConflict; got != tc.coded {
						t.Errorf("coded = %t, want %t: %v", got, tc.coded, err)
					}
					var typeErr *json.UnmarshalTypeError
					if tc.coded && !errors.As(err, &typeErr) {
						t.Errorf("err = %v, want it to keep the JSON cause", err)
					}
					if !tc.coded && !strings.Contains(err.Error(), "missing closing parenthesis") {
						t.Errorf("err = %v, want the broken rule named", err)
					}
				})
			}
		})
	}
}

// A Goose shell event always carries matcher_context, so a --payload
// without it is a flag mistake and no handler runs; a session payload
// without it still runs.
func TestHookRun_GooseShellPayloadWithoutMatcherContextIsAFlagError(t *testing.T) {
	skipWithoutPOSIXShell(t)
	dir := testutil.TempCwd(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [goose]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), "name: guard\nevent: BeforeShellExecution\nmatcher: ^git\ntarget: goose\ncommand: 'touch ran'\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "start.yaml"), "name: start\nevent: SessionStart\ntarget: goose\ncommand: 'true'\n")
	syncProject(t)
	payload := filepath.Join(dir, "payload.json")
	writeFile(t, payload, `{"event":"BeforeShellExecution","session_id":"s"}`)

	_, err := runHookRun(t, "guard", "--target", "goose", "--payload", payload)

	if errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(err.Error(), "matcher_context") {
		t.Errorf("err = %v, want %s naming matcher_context", err, errs.CodeFlagConflict)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "ran")); !os.IsNotExist(statErr) {
		t.Errorf("a handler ran without the context its matcher tests: %v", statErr)
	}
	session := filepath.Join(dir, "session.json")
	writeFile(t, session, `{"event":"SessionStart","session_id":"s"}`)
	if out, err := runHookRun(t, "start", "--target", "goose", "--payload", session); err != nil {
		t.Errorf("a session payload without matcher_context must run: %v\n%s", err, out)
	}
}
