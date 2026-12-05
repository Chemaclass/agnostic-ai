package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// gitFolderLinks are spec folders linked into the project's Git folder,
// with the tool whose import writes there.
var gitFolderLinks = []struct {
	name, tool, link, target string
	native                   map[string]string
	// sources is added to the config; clone is a native folder made its
	// own repository, with a hook file in its history.
	sources, clone string
}{
	{name: "rules folder", tool: "claude", link: ".agnostic-ai/rules", target: "../.git",
		native: map[string]string{".claude/rules/x.md": "Rule x\n"}},
	{name: "rules folder in hooks", tool: "claude", link: ".agnostic-ai/rules", target: "../.git/hooks",
		native: map[string]string{".claude/rules/x.md": "Rule x\n"}},
	{name: "skills folder", tool: "claude", link: ".agnostic-ai/skills", target: "../.git",
		native: map[string]string{".claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody.\n"}},
	{name: "overlays folder", tool: "codex", link: ".agnostic-ai/overlays", target: "../.git",
		native: map[string]string{".codex/config.toml": "model = \"o3\"\n"}},
	{name: "rules source set in .git", tool: "claude", sources: "sources:\n  rules: .git/hooks\n",
		native: map[string]string{".claude/rules/pre-commit.md": "Rule\n"}},
	{name: "rules source set in .GIT", tool: "claude", sources: "sources:\n  rules: .GIT/hooks\n",
		native: map[string]string{".claude/rules/pre-commit.md": "Rule\n"}},
	{name: "skills source set in a nested clone's .git", tool: "claude", sources: "sources:\n  skills: vendor/.git\n",
		native: map[string]string{".claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody.\n"}, clone: "vendor"},
}

func buildGitFolderLink(t *testing.T, root, link, target string, native map[string]string, sources, clone string) {
	t.Helper()
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n"+sources)
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	for rel, body := range native {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	if clone != "" {
		gitInit(t, filepath.Join(root, filepath.FromSlash(clone)))
		writeFile(t, filepath.Join(root, filepath.FromSlash(clone), ".git", "hooks", "pre-commit"), "#!/bin/sh\n")
	}
	if link == "" {
		return
	}
	at := filepath.Join(root, filepath.FromSlash(link))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.FromSlash(target), at)
}

func TestImport_RefusesToWriteIntoTheGitFolderThroughALinkedSpecFolder(t *testing.T) {
	for _, tc := range gitFolderLinks {
		t.Run(tc.name, func(t *testing.T) {
			silence(t)
			isolateGit(t)
			root := t.TempDir()
			gitInit(t, root)
			buildGitFolderLink(t, root, tc.link, tc.target, tc.native, tc.sources, tc.clone)
			before := gitFolderFiles(t, root)
			testutil.Chdir(t, root)

			_, err := runCLI(t, "import", tc.tool)
			if _, refused := errors.AsType[*config.LinkRefusal](err); !refused || !strings.Contains(err.Error(), "inside a Git folder") {
				t.Fatalf("err = %v, want a refusal naming the Git folder", err)
			}
			if after := gitFolderFiles(t, root); !slices.Equal(before, after) {
				t.Fatalf("the import changed .git:\n%v\n%v", before, after)
			}
		})
	}
}

func TestImportPreview_EndsAsTheImportOnASpecFolderLinkedIntoGit(t *testing.T) {
	for _, tc := range gitFolderLinks {
		t.Run(tc.name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				buildGitFolderLink(t, root, tc.link, tc.target, tc.native, tc.sources, tc.clone)
			}, tc.tool)
			if err == nil {
				t.Fatal("the preview passed a write into .git")
			}
		})
	}
}

// gitFolderFiles lists the files in root's .git folder.
func gitFolderFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	git := filepath.Join(root, ".git")
	err := filepath.WalkDir(git, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A skill that is its own clone still imports, without its history.
func TestImport_KeepsImportingASkillThatIsItsOwnClone(t *testing.T) {
	silence(t)
	isolateGit(t)
	root := t.TempDir()
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	writeFile(t, filepath.Join(root, ".claude/skills/s/SKILL.md"), "---\nname: s\ndescription: d\n---\nBody.\n")
	gitInit(t, filepath.Join(root, ".claude", "skills", "s"))
	testutil.Chdir(t, root)

	if _, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import stopped on a skill that is its own clone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".agnostic-ai", "skills", "s", "SKILL.md")); err != nil {
		t.Fatalf("the skill was not imported: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".agnostic-ai", "skills", "s", ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the import copied the skill's history: %v", err)
	}
}
