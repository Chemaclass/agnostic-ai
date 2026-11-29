package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestLintNearMissKeys_LeavesACommandAllowedToolsAlone(t *testing.T) {
	entries := []spec.Entry{
		{Kind: spec.KindCommand, Name: "fix", Path: "commands/fix.md", Meta: map[string]any{"name": "fix", "allowed-tools": []any{"Read"}}},
		{Kind: spec.KindSkill, Name: "sk", Path: "skills/sk/SKILL.md", Meta: map[string]any{"name": "sk", "allowed-tools": []any{"Read"}}},
	}
	if got := lintNearMissKeys(entries, []string{"claude", "cursor"}); len(got) != 0 {
		t.Errorf("want no finding, got %+v", got)
	}
	if got := lintNearMissKeys(entries[:1], []string{"cursor"}); len(got) != 1 {
		t.Errorf("Cursor writes no allowed-tools on a command: want 1 finding, got %+v", got)
	}
	skipsClaude := []spec.Entry{{Kind: spec.KindCommand, Name: "fix", Path: "commands/fix.md",
		Meta: map[string]any{"name": "fix", "allowed-tools": []any{"Read"}, "targets": []any{"cursor"}}}}
	if got := lintNearMissKeys(skipsClaude, []string{"claude", "cursor"}); len(got) != 1 {
		t.Errorf("a command that skips Claude Code: want 1 finding, got %+v", got)
	}
	agent := []spec.Entry{{Kind: spec.KindAgent, Name: "a", Path: "agents/a.md", Meta: map[string]any{"name": "a", "allowed-tools": []any{"Read"}}}}
	if got := lintNearMissKeys(agent, []string{"cursor"}); len(got) != 1 {
		t.Errorf("an agent has no allowed-tools: want 1 finding, got %+v", got)
	}
}

func TestSync_CommandFieldWarningChecksConfiguredAndSelectedTargets(t *testing.T) {
	for _, tc := range []struct {
		configured string
		selected   string
		wantWarn   bool
	}{
		{"cursor", "claude", false},
		{"claude", "cursor", false},
		{"cursor", "cursor", true},
	} {
		t.Run(tc.configured+"-select-"+tc.selected, func(t *testing.T) {
			dir := budgetProject(t, "targets: ["+tc.configured+"]\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai/commands/fix.md"), "---\nname: fix\ndescription: Fix code.\nallowed-tools: Read\n---\nFix the code.\n")
			log := captureLog(t)
			if err := runSyncOnce(dir, []string{tc.selected}, false, false, "off", 1); err != nil {
				t.Fatal(err)
			}
			if warns := strings.Contains(log.String(), "`allowed-tools:` is not a key"); warns != tc.wantWarn {
				t.Errorf("warns = %t, want %t:\n%s", warns, tc.wantWarn, log.String())
			}
		})
	}
}
