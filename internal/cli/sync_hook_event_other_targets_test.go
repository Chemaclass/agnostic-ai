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

func syncHookEventProject(t *testing.T, targets string, hooks map[string]string, config ...string) (dir, out string, err error) {
	t.Helper()
	dir = testutil.TempCwd(t)
	isolateGit(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+targets+"]\nbuiltins: []\n"+strings.Join(config, ""))
	for name, hook := range hooks {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", name+".yaml"), hook)
	}
	var stderr bytes.Buffer
	out, err = runCLIWithStderr(t, &stderr, "sync", "--gitignore=off")
	return dir, out, err
}

func mustSyncHookEventProject(t *testing.T, targets string, hooks map[string]string, config ...string) (dir, out string) {
	t.Helper()
	dir, out, err := syncHookEventProject(t, targets, hooks, config...)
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

func TestSync_NotesEveryHookOfAnEventThatRendersTheSame(t *testing.T) {
	hook := "event: PreSkillShellCommand\ncommand: ./check.sh\n"
	_, out, err := syncHookEventProject(t, "claude, codex", map[string]string{"one": hook, "two": hook}, "coverage:\n  fail-on-notes: true\n")
	if err == nil {
		t.Errorf("sync passed coverage.fail-on-notes:\n%s", out)
	}
	if !strings.Contains(out, eventNote("codex", "PreSkillShellCommand", 2)+"them)") {
		t.Errorf("no note for both hooks:\n%s", out)
	}
}

func TestSync_CountsOnlyTheHooksATargetWrites(t *testing.T) {
	command := "event: PreSkillShellCommand\ncommand: ./check.sh\n"
	http := "event: PreSkillShellCommand\ntype: http\nurl: https://example.com/hook\n"
	cases := []struct {
		name  string
		hooks map[string]string
		want  int
	}{
		{"command and http", map[string]string{"one": command, "web": http}, 1},
		{"two commands and http", map[string]string{"one": command, "two": command, "web": http}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, out := mustSyncHookEventProject(t, "claude, codex", c.hooks)
			if got := strings.Count(out, eventNote("codex", "PreSkillShellCommand", c.want)); got != 1 {
				t.Errorf("notes on %d hooks = %d, want 1:\n%s", c.want, got, out)
			}
		})
	}
}

func TestSync_SilentKeepsTheSummaryOfAForeignHookEvent(t *testing.T) {
	_, out := mustSyncHookEventProject(t, "claude, qoder", map[string]string{"skillcheck": "event: PreSkillShellCommand\ncommand: ./check.sh\n"}, "on-unsupported: silent\n")
	if strings.Contains(out, "has no effect on qoder") {
		t.Errorf("note under on-unsupported: silent:\n%s", out)
	}
	for _, target := range []string{"claude", "qoder"} {
		if !readsHookLine(out, target) {
			t.Errorf("%s not listed as reading the hook:\n%s", target, out)
		}
	}
}

func TestSync_ClineReadsAHookUnderAnyCaseOfItsEvent(t *testing.T) {
	for _, event := range []string{"pretooluse", "taskStart"} {
		t.Run(event, func(t *testing.T) {
			_, out := mustSyncHookEventProject(t, "cline, claude", map[string]string{"skillcheck": "event: " + event + "\ncommand: ./check.sh\n"})
			if !readsHookLine(out, "cline") {
				t.Errorf("cline not listed as reading the hook:\n%s", out)
			}
			if strings.Contains(out, "has no effect on cline") {
				t.Errorf("cline noted for an event it folds:\n%s", out)
			}
		})
	}
}

func TestSync_KeepsSummaryForAnEventNoTargetKnows(t *testing.T) {
	_, out := mustSyncHookEventProject(t, "claude, codex", map[string]string{"skillcheck": "event: Bogus\ncommand: ./check.sh\n"})
	for _, target := range []string{"claude", "codex"} {
		if !readsHookLine(out, target) {
			t.Errorf("%s not listed as reading the hook:\n%s", target, out)
		}
	}
}

// hookTargetsRefusingForeignEvents stop sync on a hook whose event they lack.
var hookTargetsRefusingForeignEvents = []string{"codebuddy", "grok"}

// Every hook target that writes a hook whose event it lacks says so in
// one note naming the event; the rest leave it out or stop sync.
func TestSync_EveryHookTargetSaysItLacksAnEvent(t *testing.T) {
	const event = "PreSkillShellCommand"
	targets := slices.Sorted(func(yield func(string) bool) {
		for target := range hookEventsByTarget {
			if target != "claude" && !yield(target) {
				return
			}
		}
	})
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			dir, out, err := syncHookEventProject(t, "claude, "+target, map[string]string{
				"skillcheck": "event: " + event + "\ncommand: ./check.sh\n",
			})
			refuses := slices.Contains(hookTargetsRefusingForeignEvents, target)
			if refuses || err != nil {
				if !refuses || err == nil || !strings.Contains(err.Error(), event) {
					t.Errorf("sync error = %v, want one naming %s only for %v:\n%s", err, event, hookTargetsRefusingForeignEvents, out)
				}
				return
			}
			var notes []string
			for line := range strings.SplitSeq(out, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "note:") && strings.Contains(line, target) {
					notes = append(notes, line)
				}
			}
			if writtenOutsideClaude(t, dir, event) {
				if len(notes) != 1 || !strings.Contains(notes[0], event) {
					t.Errorf("%s writes the hook; notes naming it = %q, want one naming %s:\n%s", target, notes, event, out)
				}
			} else if strings.Contains(out, eventNote(target, event, 1)) {
				t.Errorf("%s left the hook out but got the event note:\n%s", target, out)
			}
		})
	}
}

// writtenOutsideClaude reports whether a file sync wrote for a target
// other than Claude Code holds text.
func writtenOutsideClaude(t *testing.T, dir, text string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		switch rel {
		case ".agnostic-ai", ".claude", ".git":
			return filepath.SkipDir
		}
		if d.IsDir() || found {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), text) {
			found = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestHookEventsSettledByAdapter_NamesHookTargets(t *testing.T) {
	for target := range hookEventsSettledByAdapter {
		if _, writes := hookEventsByTarget[target]; !writes {
			t.Errorf("%s writes no hooks", target)
		}
	}
}
