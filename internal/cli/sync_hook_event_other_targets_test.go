package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func syncHookEventProject(t *testing.T, targets, hook string) (dir, out string) {
	t.Helper()
	dir = testutil.TempCwd(t)
	isolateGit(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+targets+"]\nbuiltins: []\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "skillcheck.yaml"), hook)
	var stderr bytes.Buffer
	stdout, err := runCLIWithStderr(t, &stderr, "sync", "--gitignore=off")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, stdout)
	}
	return dir, stdout
}

func readsHookLine(out, target string) bool {
	block := false
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, " now reads, from .agnostic-ai/:") {
			block = strings.Contains(line, " "+target+" now reads")
			continue
		}
		if block && strings.Contains(line, "hook") && strings.HasSuffix(line, "skillcheck") {
			return true
		}
	}
	return false
}

func TestSync_NotesHookEventOnlyAnotherTargetKnows(t *testing.T) {
	cases := []struct {
		name, event, knows, lacks, file string
	}{
		{"claude event reaches qoder", "PreSkillShellCommand", "claude", "qoder", ".qoder/settings.json"},
		{"qoder event reaches claude", "QueryEnd", "qoder", "claude", ".claude/settings.json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, out := syncHookEventProject(t, "claude, qoder", "event: "+c.event+"\ncommand: ./check.sh\n")
			want := c.lacks + " has no " + c.event + " event"
			if got := strings.Count(out, want); got != 1 {
				t.Errorf("notes saying %q = %d, want 1:\n%s", want, got, out)
			}
			if strings.Contains(out, c.knows+" has no "+c.event) {
				t.Errorf("%s knows %s but got a note:\n%s", c.knows, c.event, out)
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
			_, out := syncHookEventProject(t, c.targets, c.hook)
			if strings.Contains(out, " event, so hook ") {
				t.Errorf("unexpected hook event note:\n%s", out)
			}
			if !readsHookLine(out, c.reader) {
				t.Errorf("%s not listed as reading the hook:\n%s", c.reader, out)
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
