package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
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

func TestLocalImportGuardRestore_KeepsALinkToAMissingFolderAndRemovesWhatItCreated(t *testing.T) {
	dir := t.TempDir()
	kindDir := filepath.Join(dir, "rules")
	link := filepath.Join(kindDir, "linked")
	testutil.SymlinkOrSkip(t, filepath.Join(dir, "missing"), link)
	created := filepath.Join(kindDir, "new", "deeper")
	g := &localImportGuard{dirs: map[string]spec.Kind{kindDir: spec.KindRule}, saved: map[string]*savedImportFile{}}

	g.created = g.appendMissingDirs(g.created, link)
	g.created = g.appendMissingDirs(g.created, created)
	if err := os.MkdirAll(created, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := g.restore(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the restore removed the link: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(kindDir, "new")); !os.IsNotExist(err) {
		t.Errorf("the restore kept a folder the run created: %v", err)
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
