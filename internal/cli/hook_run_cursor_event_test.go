package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Sync writes a hook's `event:` to .cursor/hooks.json as written, so a
// Claude Code event name lands there too. hook run says so beside the
// "not run" line.
func TestHookRun_CursorNotesWhenSyncWritesAnEventCursorDoesNotList(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	mustSync(t)
	body, err := os.ReadFile(filepath.Join(".cursor", "hooks.json"))
	if err != nil || !strings.Contains(string(body), `"PreToolUse"`) {
		t.Fatalf("sync must write the event as written: %v\n%s", err, body)
	}
	const note = "  note: sync writes this hook to .cursor/hooks.json under PreToolUse, which Cursor does not list as a hook event; add target-exclude: cursor, or use on: with a portable event\n"

	out, _ := runHookRun(t, "guard", "--bash", "ls", "--target", "cursor")
	if want := "cursor: not run (cursor has no PreToolUse event)\n" + note; !strings.HasPrefix(out, want) {
		t.Errorf("output = %q, want prefix %q", out, want)
	}

	out, _ = runHookRun(t, "guard", "--bash", "ls", "--target", "cursor", "--json")
	if !strings.Contains(out, `"reason": "cursor has no PreToolUse event"`) || !strings.Contains(out, "sync writes this hook to .cursor/hooks.json under PreToolUse") {
		t.Errorf("JSON misses the reason or the note:\n%s", out)
	}
}

// A hook sync writes nothing for gets no such note, and a prompt hook
// sync does write gets it.
func TestHookRun_CursorNotesOnlyForAHookSyncWrites(t *testing.T) {
	hookRunProject(t, "name: guard\nevent: PreToolUse\nrun: echo hi\n")
	out, _ := runHookRun(t, "guard", "--bash", "ls", "--target", "cursor")
	if out != "cursor: not run (cursor has no PreToolUse event)\n" {
		t.Errorf("a hook with nothing to run must get no note:\n%s", out)
	}

	hookRunProject(t, "name: guard\nevent: PreToolUse\ntype: prompt\nprompt: Check it.\n")
	mustSync(t)
	body, err := os.ReadFile(filepath.Join(".cursor", "hooks.json"))
	if err != nil || !strings.Contains(string(body), `"PreToolUse"`) {
		t.Fatalf("sync must write the prompt hook: %v\n%s", err, body)
	}
	out, _ = runHookRun(t, "guard", "--bash", "ls", "--target", "cursor")
	if !strings.Contains(out, "note: sync writes this hook to .cursor/hooks.json under PreToolUse") {
		t.Errorf("a prompt hook sync writes must get the note:\n%s", out)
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

// The Cursor note does not change the result: a run that passes on
// the other targets still passes --expect.
func TestHookRun_CursorNoteDoesNotChangeTheExitCode(t *testing.T) {
	skipWithoutPOSIXShell(t)
	hookRunProject(t, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: 'cat >/dev/null; exit 2'\n")
	mustSync(t)
	out, err := runHookRun(t, "guard", "--bash", "ls", "--expect", "block")
	if err != nil || !strings.Contains(out, "claude: block (exit 2") || !strings.Contains(out, "codex: block (exit 2") {
		t.Errorf("err = %v\n%s", err, out)
	}
}
