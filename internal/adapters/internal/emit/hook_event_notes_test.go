package emit

import (
	"bytes"
	"strings"
	"testing"
)

func TestHookEventLacked_PrintsFixLine(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	notes := NewNotes(&out)
	notes.HookEventLacked("qoder", "PreSkillShellCommand", 2)
	notes.FlushCoverageNotesTo(&out)
	want := "  note: `event` on 2 hooks has no effect on qoder (no PreSkillShellCommand event there, though sync still writes them)\n    fix: " + hookEventLackedFix + "\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("notes =\n%s\nwant\n%s", out.String(), want)
	}
}
