package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// localSkillWithDanglingFolderProject has a local skill named team, a
// shared team skill whose refs folder is a link to a missing folder, and
// a claude team skill with a file in refs that the import copies.
func localSkillWithDanglingFolderProject(t *testing.T) string {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
	writeFile(t, "AGENTS.md", "# Project\n")
	writeFile(t, ".claude/skills/team/SKILL.md", "---\nname: team\ndescription: Native.\n---\nNative\n")
	writeFile(t, ".claude/skills/team/refs/a.md", "A\n")
	writeFile(t, ".agnostic-ai/skills/team/SKILL.md", "---\nname: team\ndescription: Shared.\n---\nShared\n")
	writeFile(t, ".agnostic-ai/local/skills/team/SKILL.md", "---\nname: team\ndescription: Mine.\n---\nMine\n")
	target := filepath.Join("..", "..", "..", "missing")
	testutil.SymlinkOrSkip(t, target, filepath.Join(".agnostic-ai", "skills", "team", "refs"))
	return target
}

func TestImport_TheLocalGuardKeepsALinkToAMissingFolderInsideASpecFolder(t *testing.T) {
	for _, args := range [][]string{{"import", "claude"}, {"import", "claude", "--overwrite"}} {
		t.Run(args[len(args)-1], func(t *testing.T) {
			want := localSkillWithDanglingFolderProject(t)

			if out, err := runCLI(t, args...); err == nil {
				t.Fatalf("import wrote through a link to a missing folder:\n%s", out)
			}

			if got, err := os.Readlink(filepath.Join(".agnostic-ai", "skills", "team", "refs")); err != nil || got != want {
				t.Errorf("the refs link = %q (%v), want it kept as %s", got, err, want)
			}
		})
	}
}

func TestImport_TheLocalGuardKeepsALinkToAMissingFileInsideASpecFolder(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
	writeFile(t, "AGENTS.md", "# Project\n")
	writeFile(t, ".claude/skills/team/SKILL.md", "---\nname: team\ndescription: Native.\n---\nNative\n")
	writeFile(t, ".claude/skills/team/refs/a.md", "A\n")
	writeFile(t, ".agnostic-ai/skills/team/SKILL.md", "---\nname: team\ndescription: Shared.\n---\nShared\n")
	writeFile(t, ".agnostic-ai/local/skills/team/SKILL.md", "---\nname: team\ndescription: Mine.\n---\nMine\n")
	want := filepath.Join("..", "..", "..", "..", "missing.md")
	link := filepath.Join(".agnostic-ai", "skills", "team", "refs", "a.md")
	testutil.SymlinkOrSkip(t, want, link)

	if out, err := runCLI(t, "import", "claude", "--overwrite"); err == nil {
		t.Fatalf("import wrote through a link to a missing file:\n%s", out)
	}

	if got, err := os.Readlink(link); err != nil || got != want {
		t.Errorf("the a.md link = %q (%v), want it kept as %s", got, err, want)
	}
}
