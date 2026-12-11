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
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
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
			if _, refused := errors.AsType[*projectfs.LinkRefusal](err); !refused || !strings.Contains(err.Error(), "inside a Git folder") {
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
			_, err := previewAndFailedImport(t, func(t *testing.T, root, _ string) {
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

// A skill or rules folder that is its own clone still imports, without
// its history.
func TestImport_KeepsImportingAFolderThatIsItsOwnClone(t *testing.T) {
	skill := "---\nname: s\ndescription: d\n---\nBody.\n"
	for _, tc := range []struct {
		name, tool, clone, spec string
		existing                map[string]string
	}{
		{name: "claude skill", tool: "claude", clone: ".claude/skills/s", spec: ".agnostic-ai/skills/s"},
		{name: "codex skill", tool: "codex", clone: ".agents/skills/s", spec: ".agnostic-ai/skills/s"},
		{name: "codex skill merged into a spec", tool: "codex", clone: ".agents/skills/s", spec: ".agnostic-ai/skills/s",
			existing: map[string]string{".agnostic-ai/skills/s/SKILL.md": skill}},
		{name: "claude rules folder", tool: "claude", clone: ".claude/rules", spec: ".agnostic-ai/rules"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			silence(t)
			isolateGit(t)
			root := t.TempDir()
			gitInit(t, root)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
			writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
			if strings.Contains(tc.clone, "skills") {
				writeFile(t, filepath.Join(root, filepath.FromSlash(tc.clone), "SKILL.md"), skill)
			} else {
				writeFile(t, filepath.Join(root, filepath.FromSlash(tc.clone), "x.md"), "Rule x\n")
			}
			for rel, body := range tc.existing {
				writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
			}
			gitInit(t, filepath.Join(root, filepath.FromSlash(tc.clone)))
			// A branch named like a spec file, which a walk for .md finds.
			writeFile(t, filepath.Join(root, filepath.FromSlash(tc.clone), ".git", "refs", "heads", "notes.md"), "0\n")
			testutil.Chdir(t, root)

			if _, err := runCLI(t, "import", tc.tool); err != nil {
				t.Fatalf("import stopped on a folder that is its own clone: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(tc.spec), ".git")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the import copied the clone's history: %v", err)
			}
		})
	}
}

// The preview copy holds a skill folder that is its own clone, without
// its history, so it plans the files the import writes (#4717).
func TestImportPreview_PlansAFolderThatIsItsOwnClone(t *testing.T) {
	skill := "---\nname: s\ndescription: d\n---\nBody.\n"
	for _, tc := range []struct {
		name, tool, clone string
	}{
		{name: "claude skill", tool: "claude", clone: ".claude/skills/s"},
		{name: "codex skill", tool: "codex", clone: ".agents/skills/s"},
		{name: "folder inside a claude skill", tool: "claude", clone: ".claude/skills/s/sub"},
		{name: "claude rules folder", tool: "claude", clone: ".claude/rules"},
		{name: "folder inside a claude rules folder", tool: "claude", clone: ".claude/rules/team"},
		{name: "folder inside a cursor rules folder", tool: "cursor", clone: ".cursor/rules/team"},
		{name: "cursor skills folder", tool: "cursor", clone: ".cursor/skills"},
		{name: "goose plugin", tool: "goose", clone: ".agents/plugins/p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _ = previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				if strings.Contains(tc.clone, "skills") || strings.Contains(tc.clone, "plugins") {
					skillDir := tc.clone
					switch filepath.Base(skillDir) {
					case "sub":
						skillDir = filepath.Dir(skillDir)
					case "skills":
						skillDir = filepath.Join(skillDir, "s")
					case "p":
						skillDir = filepath.Join(skillDir, "skills", "s")
					}
					writeFile(t, filepath.Join(root, filepath.FromSlash(skillDir), "SKILL.md"), skill)
					writeFile(t, filepath.Join(root, filepath.FromSlash(skillDir), "ref.md"), "Ref.\n")
				} else {
					name := "x.md"
					if tc.tool == "cursor" {
						name = "x.mdc"
					}
					writeFile(t, filepath.Join(root, filepath.FromSlash(tc.clone), name), "Rule x\n")
				}
				gitInit(t, filepath.Join(root, filepath.FromSlash(tc.clone)))
				writeFile(t, filepath.Join(root, filepath.FromSlash(tc.clone), ".git", "refs", "heads", "notes.md"), "0\n")
			}, tc.tool)
		})
	}
}
