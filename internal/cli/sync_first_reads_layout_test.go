package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The cursor block's names did not line up with the claude and codex
// blocks, and a kind in two places named one rule's file.
func TestSync_FirstRunReadsTableLinesUpAcrossTools(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\n")
	writeFile(t, ".agnostic-ai/agents/helper.md", "---\nname: helper\ndescription: Helps\n---\nHelp.\n")
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Reviews code\n---\nReview.\n")
	writeFile(t, ".agnostic-ai/rules/no-console-log.md", "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n")
	log := captureLog(t)

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	row := func(kind, location, names string) string {
		return fmt.Sprintf("    %-16s %-25s %s", kind, location, names)
	}
	want := strings.Join([]string{
		"✓ claude now reads, from .agnostic-ai/:",
		"    instructions     CLAUDE.md",
		row("1 rule", ".claude/rules/", "no-console-log"),
		row("1 skill", ".claude/skills/", "review"),
		row("1 agent", ".claude/agents/", "helper"),
		"✓ cursor now reads, from .agnostic-ai/:",
		row("1 rule", ".cursor/rules/, AGENTS.md", "no-console-log"),
		row("1 skill", ".cursor/skills/review/", "review"),
		row("1 agent", ".cursor/agents/", "helper"),
		"✓ codex now reads, from .agnostic-ai/:",
		"    instructions     AGENTS.md",
		row("1 rule", "AGENTS.md", "no-console-log"),
		row("1 skill", ".agents/skills/", "review"),
		row("1 agent", ".codex/agents/", "helper"),
		"  edit .agnostic-ai/ and run agnostic-ai sync to change what every tool reads",
	}, "\n") + "\n"
	got := log.String()
	if i := strings.Index(got, "✓ claude now reads"); i >= 0 {
		got = got[i:]
	}
	if got != want {
		t.Errorf("now reads table:\n%s\nwant:\n%s", got, want)
	}
}

// A tool with nothing to list printed a bare heading.
func TestSync_FirstRunSkipsAToolWithNothingToList(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor]\n")
	log := captureLog(t)

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if strings.Contains(log.String(), "cursor now reads") {
		t.Errorf("cursor has nothing to list, yet got a heading:\n%s", log.String())
	}
	if !strings.Contains(log.String(), "✓ claude now reads, from .agnostic-ai/:\n    instructions     CLAUDE.md\n") {
		t.Errorf("claude lost its block:\n%s", log.String())
	}
}
