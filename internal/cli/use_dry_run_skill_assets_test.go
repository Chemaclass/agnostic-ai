//go:build !windows

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The import leaves out a native skill asset that is a link, as it
// leaves out any link in a skill folder. The preview copy holds a link
// into an ignored folder or out of the project as a plain file, so the
// dry run lists only what the real run writes when it asks the
// project's file (#4619).
func TestUseDryRun_LeavesOutALinkedNativeSkillAsset(t *testing.T) {
	for _, tc := range []struct {
		name, tool, skills, target string
	}{
		{name: "claude, ignored folder", tool: "claude", skills: ".claude/skills", target: "private/r.md"},
		{name: "claude, outside the project", tool: "claude", skills: ".claude/skills", target: "../outside/r.md"},
		{name: "claude, tracked file", tool: "claude", skills: ".claude/skills", target: "docs/r.md"},
		{name: "codex, ignored folder", tool: "codex", skills: ".agents/skills", target: "private/r.md"},
		{name: "codex, outside the project", tool: "codex", skills: ".agents/skills", target: "../outside/r.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := useDryRunProject(t)
			silence(t)
			gitInit(t, root)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "private/\n")
			writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
			skill := filepath.Join(root, filepath.FromSlash(tc.skills), "s")
			writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: s\ndescription: d\n---\nBody.\n")
			writeFile(t, filepath.Join(skill, "ok.md"), "ok\n")
			target := filepath.Join(root, filepath.FromSlash(tc.target))
			writeFile(t, target, "Linked "+linkedMarker+"\n")
			ref := filepath.Join(skill, "ref.md")
			testutil.SymlinkOrSkip(t, relativeTo(t, ref, target), ref)
			git(t, root, "add", "-A")

			out := assertDryRunMatchesRealRun(t, root, tc.tool)

			if strings.Contains(out, "ref.md") || strings.Contains(out, linkedMarker) {
				t.Errorf("the dry run lists the linked asset:\n%s", out)
			}
		})
	}
}
