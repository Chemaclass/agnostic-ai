package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// cursorDroppedNote is the hook run note for a hook sync leaves out of
// .cursor/hooks.json, in a project where Claude Code gets it too.
const cursorDroppedNote = "  note: sync leaves this hook out of .cursor/hooks.json, since Cursor has no PreToolUse event; use on: with a portable event, or set x-cursor.event\n" +
	"  note: Cursor runs the Claude Code copy from .claude/settings.json while its third-party hooks setting is on; hook run does not run that copy\n"

// Sync, lint, and hook run read one Cursor event list: a Claude Code
// event name stays out of .cursor/hooks.json, sync and lint say so, and
// hook run says why it did not run the hook there (#4215).
func TestSync_CursorLeavesOutAClaudeEventAndLintSaysSo(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	notes := new(bytes.Buffer)
	out, err := runCLIWithStderr(t, notes, "sync", "--gitignore=off")
	if err != nil {
		t.Fatalf("sync must still pass under the default policy: %v\n%s", err, out)
	}
	guard := filepath.Join(".agnostic-ai", "hooks", "guard.yaml")
	if !strings.Contains(notes.String(), "note: 1 hook reaches cursor only in the source dir ("+guard+": Cursor has no PreToolUse event, so sync leaves hook \"guard\" out of .cursor/hooks.json; use on: with a portable event, or set x-cursor.event)") {
		t.Errorf("sync must report the skipped hook:\n%s", notes)
	}
	if body, err := os.ReadFile(filepath.Join(".cursor", "hooks.json")); err == nil && strings.Contains(string(body), "PreToolUse") {
		t.Errorf(".cursor/hooks.json must not carry PreToolUse:\n%s", body)
	}

	out, err = runCLI(t, "lint")
	finding := "LINT070 [warn] " + guard + ": Hook \"guard\" reaches cursor with event PreToolUse, which .cursor/hooks.json does not have, so sync leaves it out there. Use on: with a portable event, set x-cursor.event, or add target-exclude: cursor. Cursor runs the Claude Code copy from .claude/settings.json while its third-party hooks setting is on"
	if err != nil || !strings.Contains(out, finding) {
		t.Errorf("lint must warn and pass: %v\n%s", err, out)
	}

	out, _ = runHookRun(t, "guard", "--bash", "ls", "--target", "cursor")
	if want := "cursor: not run (cursor has no PreToolUse event)\n" + cursorDroppedNote; !strings.HasPrefix(out, want) {
		t.Errorf("output = %q, want prefix %q", out, want)
	}
	out, _ = runHookRun(t, "guard", "--bash", "ls", "--target", "cursor", "--json")
	if !strings.Contains(out, `"reason": "cursor has no PreToolUse event"`) || !strings.Contains(out, "sync leaves this hook out of .cursor/hooks.json") {
		t.Errorf("JSON misses the reason or the note:\n%s", out)
	}
}

// On-unsupported error turns the skipped Cursor hook into a sync failure.
func TestSync_CursorClaudeEventFailsUnderOnUnsupportedError(t *testing.T) {
	dir := hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor]\non-unsupported: error\n")
	_, err := runCLI(t, "sync", "--gitignore=off")
	if err == nil || !strings.Contains(err.Error(), `cursor: hook "guard" skipped (Cursor has no PreToolUse event)`) {
		t.Errorf("err = %v", err)
	}
}

// A hook with nothing to run gets no note, and a hook that reaches
// Cursor alone gets no note about a Claude Code copy.
func TestHookRun_CursorNotesOnlyForAHookSyncLeavesOut(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\nrun: echo hi\n")
	out, _ := runHookRun(t, "guard", "--bash", "ls", "--target", "cursor")
	if out != "cursor: not run (cursor has no PreToolUse event)\n" {
		t.Errorf("a hook with nothing to run must get no note:\n%s", out)
	}

	hookRunProject(t, "name: guard\nevent: PreToolUse\ntarget: cursor\ntype: prompt\nprompt: Check it.\n")
	out, _ = runHookRun(t, "guard", "--bash", "ls")
	want := "cursor: not run (cursor has no PreToolUse event)\n  note: sync leaves this hook out of .cursor/hooks.json, since Cursor has no PreToolUse event; use on: with a portable event, or set x-cursor.event\n"
	if out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

// Every other target shares hookRunEvent with Cursor: an event it does
// not have still prints one "not run" line and nothing else.
func TestHookRun_UnknownEventOnOtherTargetsIsUnchanged(t *testing.T) {
	const event = "beforeShellExecution"
	for _, target := range hookrun.Targets() {
		if target == "cursor" {
			continue
		}
		t.Run(target, func(t *testing.T) {
			if _, known := hookEventsByTarget[target][event]; known {
				t.Fatalf("%s has %s; pick another event for this test", target, event)
			}
			dir := testutil.TempCwd(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"), "name: guard\nevent: "+event+"\ncommand: 'cat >/dev/null; exit 2'\n")

			out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
			reason := target + " has no " + event + " event"
			if want := target + ": not run (" + reason + ")\n"; out != want {
				t.Errorf("output = %q, want %q", out, want)
			}
			if want := "hook guard ran on no target (" + target + ": " + reason + ")"; err == nil || err.Error() != want {
				t.Errorf("err = %v, want %q", err, want)
			}
		})
	}
}

// Cursor runs the Claude Code copy from .claude/settings.json, so a
// hook Claude Code gets too does not fail --expect on Cursor (#4245).
func TestHookRun_CursorRunsTheClaudeCopySoExpectPasses(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	mustSync(t)
	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	if err != nil || !strings.Contains(out, "claude: block (exit 2") || !strings.Contains(out, "codex: block (exit 2") || !strings.Contains(out, cursorDroppedNote) {
		t.Errorf("err = %v\n%s", err, out)
	}
}

// With no Claude Code copy, Cursor runs the hook in no form, so the
// run fails --expect; without --expect it still passes.
func TestHookRun_CursorWithNoClaudeCopyFailsExpect(t *testing.T) {
	skipWithoutPOSIXShell(t)
	for name, hook := range map[string]string{
		"claude excluded":     "name: guard\nevent: PreToolUse\nmatcher: Bash\ntarget-exclude: claude\ncommand: 'cat >/dev/null; exit 2'\n",
		"claude not a target": "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := hookRunProject(t, hook)
			if name == "claude not a target" {
				writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex, cursor]\n")
			}
			mustSync(t)
			out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
			const want = "hook guard: expected block, got codex block, cursor not run (cursor has no PreToolUse event)"
			if err == nil || err.Error() != want {
				t.Errorf("err = %v, want %q\n%s", err, want, out)
			}
			if strings.Contains(out, "Claude Code copy") {
				t.Errorf("no Claude Code copy exists, so no note about one:\n%s", out)
			}
			if out, err := runHookRun(t, "guard", "--bash", "ls"); err != nil {
				t.Errorf("without --expect the run passes: %v\n%s", err, out)
			}
		})
	}
}
