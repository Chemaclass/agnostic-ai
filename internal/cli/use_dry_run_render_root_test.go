package cli

import (
	"os/exec"
	"strings"
	"testing"
)

// Every render that writes an absolute path from the project root, or a
// path found by walking up from it, names the project and not the copy
// the plan runs in. A project synced with all of them on plans nothing
// for a use of a tool it already has (#4188).
func TestUseDryRun_PlansNothingForAProjectThatNamesItsOwnRoot(t *testing.T) {
	isolateGit(t)
	dir, _ := useDryRunProject(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\n"+
		"targets: [claude, codex, gemini, qwen, cursor, copilot, cline, windsurf, opencode, antigravity, kiro, qoder, factory, kilo, pi, grok]\n"+
		"builtins: [memory, handoff, handoff-hook]\n"+
		"gitignore:\n  enabled: true\n  commit: [\"grok:instructions\"]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".agnostic-ai/hooks/check.yaml", "name: check\nevent: PreToolUse\nscript: check.sh\n")
	writeFile(t, ".agnostic-ai/hooks/check.sh", "#!/bin/sh\nexit 0\n")
	writeFile(t, ".agnostic-ai/hooks/guard.yaml", "name: guard\nevent: Stop\ncommand: '\"${CLAUDE_PROJECT_DIR}/custom/guard.sh\"'\n")
	writeFile(t, ".agnostic-ai/skills/rev/SKILL.md", "---\nname: rev\ndescription: Reviews a change.\n---\n\nReview it.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	out := assertDryRunMatchesRealRun(t, dir, "claude")

	if _, plan, _ := strings.Cut(out, "sync plan:\n"); !strings.HasPrefix(plan, "\U00002713 would sync") {
		t.Errorf("the plan lists changes for a use that changes nothing:\n%s", out)
	}
}
