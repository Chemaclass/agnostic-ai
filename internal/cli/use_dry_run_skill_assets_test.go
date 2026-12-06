//go:build !windows

package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The import leaves out a native skill asset that is a link to a
// tracked file, as it leaves out any link in a skill folder, and the dry
// run lists only what the real run writes (#4619). A link into an
// ignored folder or out of the project stops both runs (#4669).
func TestUseDryRun_LeavesOutALinkedNativeSkillAsset(t *testing.T) {
	for _, tc := range []struct {
		name, tool, skills, target string
		// specs are spec files written first, project-relative.
		specs map[string]string
	}{
		{name: "claude, ignored folder", tool: "claude", skills: ".claude/skills", target: "private/r.md"},
		{name: "claude, outside the project", tool: "claude", skills: ".claude/skills", target: "../outside/r.md"},
		{name: "claude, tracked file", tool: "claude", skills: ".claude/skills", target: "docs/r.md"},
		{name: "codex, ignored folder", tool: "codex", skills: ".agents/skills", target: "private/r.md"},
		{name: "codex, outside the project", tool: "codex", skills: ".agents/skills", target: "../outside/r.md"},
		{name: "codex, merged into an existing skill", tool: "codex", skills: ".agents/skills", target: "private/r.md",
			specs: map[string]string{".agnostic-ai/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody.\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := useDryRunProject(t)
			silence(t)
			gitInit(t, root)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "private/\n")
			writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
			for rel, body := range tc.specs {
				writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
			}
			link := "ref.md"
			skill := filepath.Join(root, filepath.FromSlash(tc.skills), "s")
			writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: s\ndescription: d\n---\nBody.\n")
			writeFile(t, filepath.Join(skill, "ok.md"), "ok\n")
			target := filepath.Join(root, filepath.FromSlash(tc.target))
			writeFile(t, target, "---\nname: s\ndescription: d\n---\nLinked "+linkedMarker+"\n")
			ref := filepath.Join(skill, link)
			testutil.SymlinkOrSkip(t, relativeTo(t, ref, target), ref)
			git(t, root, "add", "-A")

			// import refuses a link into an ignored folder or out of the
			// project, and use stops on it the same way (#4669).
			if tc.target != "docs/r.md" {
				out, dryErr := useOutput(t, "use", tc.tool, "--dry-run")
				before := useSnapshot(t, root)
				_, realErr := useOutput(t, "use", tc.tool)
				if note, ok := errors.AsType[*useRollbackNote](realErr); ok {
					realErr = note.err
				}
				if dryErr == nil || realErr == nil || dryErr.Error() != realErr.Error() {
					t.Fatalf("the dry run ends with %v, the real run with %v\n%s", dryErr, realErr, out)
				}
				if !strings.Contains(realErr.Error(), "refusing to read "+filepath.ToSlash(filepath.Join(tc.skills, "s", link))) {
					t.Errorf("use does not name the linked file: %v", realErr)
				}
				for _, p := range useRunChanges(before, useSnapshot(t, root)) {
					if strings.HasPrefix(p, ".agnostic-ai/") {
						t.Errorf("the refused run wrote %s", p)
					}
				}
				return
			}

			out := assertDryRunMatchesRealRun(t, root, tc.tool)

			if strings.Contains(out, "ref.md") || strings.Contains(out, linkedMarker) {
				t.Errorf("the dry run lists the linked asset:\n%s", out)
			}
		})
	}
}
