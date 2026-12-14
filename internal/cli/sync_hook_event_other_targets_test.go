package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func syncHookEventProject(t *testing.T, targets string, hooks map[string]string) (dir, out string, err error) {
	t.Helper()
	dir = testutil.TempCwd(t)
	isolateGit(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+targets+"]\nbuiltins: []\n")
	for name, hook := range hooks {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", name+".yaml"), hook)
	}
	var stderr bytes.Buffer
	out, err = runCLIWithStderr(t, &stderr, "sync", "--gitignore=off")
	return dir, out, err
}

func mustSyncHookEventProject(t *testing.T, targets string, hooks map[string]string) (dir, out string) {
	t.Helper()
	dir, out, err := syncHookEventProject(t, targets, hooks)
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	return dir, out
}

func readsHookLine(out, target string) bool {
	block := false
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, " now reads, from .agnostic-ai/:") {
			block = strings.Contains(line, " "+target+" now reads")
			continue
		}
		if block && strings.Contains(line, " hook") && strings.HasSuffix(line, "skillcheck") {
			return true
		}
	}
	return false
}

func eventNote(target, event string, hooks int) string {
	label := "1 hook"
	if hooks > 1 {
		label = "2 hooks"
	}
	return "`event` on " + label + " has no effect on " + target + " (no " + event + " event there, though sync still writes "
}

func TestSync_NotesHookEventOnlyAnotherTargetKnows(t *testing.T) {
	cases := []struct {
		name, hook, event, knows, lacks, file string
	}{
		{"claude event reaches qoder", "event: PreSkillShellCommand\ncommand: ./check.sh\n", "PreSkillShellCommand", "claude", "qoder", ".qoder/settings.json"},
		{"qoder event reaches claude", "event: QueryEnd\ncommand: ./check.sh\n", "QueryEnd", "qoder", "claude", ".claude/settings.json"},
		{"override names an event the target lacks", "event: PreToolUse\ncommand: ./check.sh\nx-qoder:\n  event: PreSkillShellCommand\n", "PreSkillShellCommand", "claude", "qoder", ".qoder/settings.json"},
		{"portable hook with an override", "on: session-start\ncommand: ./check.sh\nx-qoder:\n  event: PreSkillShellCommand\n", "PreSkillShellCommand", "claude", "qoder", ".qoder/settings.json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, out := mustSyncHookEventProject(t, "claude, qoder", map[string]string{"skillcheck": c.hook})
			if got := strings.Count(out, eventNote(c.lacks, c.event, 1)); got != 1 {
				t.Errorf("notes for %s = %d, want 1:\n%s", c.lacks, got, out)
			}
			if !strings.Contains(out, "    fix: scope the hook with `targets:`") {
				t.Errorf("no fix line:\n%s", out)
			}
			if strings.Contains(out, "has no effect on "+c.knows) {
				t.Errorf("%s knows the event but got a note:\n%s", c.knows, out)
			}
			raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(c.file)))
			if err != nil || !strings.Contains(string(raw), c.event) {
				t.Errorf("%s lost the hook (%v):\n%s", c.file, err, raw)
			}
			if readsHookLine(out, c.lacks) {
				t.Errorf("%s listed as reading a hook whose event it lacks:\n%s", c.lacks, out)
			}
			if !readsHookLine(out, c.knows) {
				t.Errorf("%s not listed as reading the hook:\n%s", c.knows, out)
			}
		})
	}
}

func TestSync_FoldsHookEventNotesPerEvent(t *testing.T) {
	hook := "event: PreSkillShellCommand\ncommand: ./check.sh\n"
	_, out := mustSyncHookEventProject(t, "claude, qoder", map[string]string{"one": hook, "two": hook})
	if got := strings.Count(out, eventNote("qoder", "PreSkillShellCommand", 2)+"them)"); got != 1 {
		t.Errorf("folded notes = %d, want 1:\n%s", got, out)
	}
	if strings.Contains(out, "`event` on 1 hook") {
		t.Errorf("a note per hook:\n%s", out)
	}
}

func TestSync_NoHookEventNoteForAHookTheTargetLeavesOut(t *testing.T) {
	_, out := mustSyncHookEventProject(t, "claude, codex", map[string]string{
		"skillcheck": "event: PreSkillShellCommand\ntype: http\nurl: https://example.com/hook\n",
	})
	if strings.Contains(out, "has no effect on codex") {
		t.Errorf("noted a hook codex never wrote:\n%s", out)
	}
	if _, err := os.Stat(".codex/hooks.json"); err == nil {
		t.Errorf("codex wrote the http hook")
	}
}

func TestSync_NoHookEventNoteWhenEveryTargetKnowsIt(t *testing.T) {
	cases := []struct {
		name, targets, reader, hook string
	}{
		{"shared event", "claude, qoder", "qoder", "event: PreToolUse\ncommand: ./check.sh\n"},
		{"target override", "claude, qoder", "qoder", "event: PreSkillShellCommand\ncommand: ./check.sh\nx-qoder:\n  event: PreToolUse\n"},
		{"kiro alias", "copilot, kiro", "kiro", "event: permissionRequest\ncommand: ./check.sh\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, out := mustSyncHookEventProject(t, c.targets, map[string]string{"skillcheck": c.hook})
			if strings.Contains(out, " event there, though sync still writes ") {
				t.Errorf("unexpected hook event note:\n%s", out)
			}
			if !readsHookLine(out, c.reader) {
				t.Errorf("%s not listed as reading the hook:\n%s", c.reader, out)
			}
		})
	}
}

// Every hook target decides what a hook whose event it lacks gets: a note
// that names it, from this check or from its own writer, or an error.
func TestSync_EveryHookTargetSaysItLacksAnEvent(t *testing.T) {
	targets := slices.Sorted(func(yield func(string) bool) {
		for target := range hookEventsByTarget {
			if target != "claude" && !yield(target) {
				return
			}
		}
	})
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			_, out, err := syncHookEventProject(t, "claude, "+target, map[string]string{
				"skillcheck": "event: PreSkillShellCommand\ncommand: ./check.sh\n",
			})
			if err != nil {
				return
			}
			notes := 0
			for line := range strings.SplitSeq(out, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "note:") && strings.Contains(line, target) {
					notes++
				}
			}
			if notes != 1 {
				t.Errorf("notes naming %s = %d, want 1:\n%s", target, notes, out)
			}
		})
	}
}

func TestHookEventsSettledByAdapter_NamesHookTargets(t *testing.T) {
	for target := range hookEventsSettledByAdapter {
		if _, writes := hookEventsByTarget[target]; !writes {
			t.Errorf("%s writes no hooks", target)
		}
	}
}
