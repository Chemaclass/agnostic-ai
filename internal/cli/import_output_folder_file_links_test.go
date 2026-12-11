package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An outputs setting names the folder an importer reads in place of the
// tool's own, so a file link there gets the rule a file link in the
// tool's own folder gets.
func TestImport_RefusesAFileLinkBelowAnOutputFolder(t *testing.T) {
	for _, tc := range []struct {
		name, tool, setting, folder, file, want string
		target                                  func(root, outside string) string
		ignore                                  bool
	}{
		{name: "agents folder, outside the repository", tool: "antigravity", setting: "antigravity:\n    agents-dir: myagents", folder: "myagents", file: "priv-agent.md", want: "it is a link to",
			target: func(_, outside string) string { return filepath.Join(outside, "priv.md") }},
		{name: "commands folder, outside the repository", tool: "codebuddy", setting: "codebuddy:\n    commands-dir: mycmds", folder: "mycmds", file: "priv-cmd.md", want: "it is a link to",
			target: func(_, outside string) string { return filepath.Join(outside, "priv.md") }},
		{name: "agents folder, an ignored file", tool: "antigravity", setting: "antigravity:\n    agents-dir: myagents", folder: "myagents", file: "e.md", want: ".env", ignore: true,
			target: func(root, _ string) string { return filepath.Join(root, ".env") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			printed, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: ["+tc.tool+"]\noutputs:\n  "+tc.setting+"\n")
				writeFile(t, filepath.Join(outside, "priv.md"), "---\nname: priv\ndescription: private\n---\nOUTSIDESECRET\n")
				if tc.ignore {
					writeFile(t, filepath.Join(root, ".env"), "---\nname: e\ndescription: env\n---\nOUTSIDESECRET\n")
					writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
				}
				link := filepath.Join(root, tc.folder, tc.file)
				writeFile(t, filepath.Join(root, tc.folder, "keep.md"), "---\nname: keep\ndescription: kept\n---\nKept.\n")
				testutil.SymlinkOrSkip(t, relativeTo(t, link, tc.target(root, outside)), link)
				git(t, root, "add", "-A")
				git(t, root, "commit", "-q", "-m", "linked file in an output folder")
			}, tc.tool)
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), filepath.Join(tc.folder, tc.file)) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("the import ends with %v, want a refusal naming %s and %q", err, filepath.Join(tc.folder, tc.file), tc.want)
			}
			if strings.Contains(printed, "OUTSIDESECRET") {
				t.Errorf("the preview printed the linked file's text:\n%s", printed)
			}
		})
	}
}

func TestImport_ReadsAFileLinkBelowAnOutputFolderThatStaysInside(t *testing.T) {
	_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [antigravity]\noutputs:\n  antigravity:\n    agents-dir: myagents\n")
		writeFile(t, filepath.Join(root, "docs", "in.md"), "---\nname: in\ndescription: inside\n---\nInside.\n")
		link := filepath.Join(root, "myagents", "in.md")
		testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "docs", "in.md")), link)
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "linked file inside the project")
	}, "antigravity")
	if err != nil {
		t.Fatalf("want the import to read a link inside the project, got %v", err)
	}
	if data := readFile(t, filepath.Join(".agnostic-ai", "agents", "in.md")); !strings.Contains(data, "Inside.") {
		t.Errorf("the linked agent was not imported: %q", data)
	}
}

// A file setting is read as named, so a link there gets the file rule.
func TestImport_RefusesAFileSettingLinkedOutside(t *testing.T) {
	printed, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [ellipsis]\noutputs:\n  ellipsis:\n    review-file: myreview.yaml\n")
		writeFile(t, filepath.Join(outside, "priv.yaml"), "instructions: OUTSIDESECRET\n")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "myreview.yaml"), filepath.Join(outside, "priv.yaml")), filepath.Join(root, "myreview.yaml"))
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "linked review file")
	}, "ellipsis")
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "myreview.yaml") {
		t.Fatalf("the import ends with %v, want a refusal naming myreview.yaml", err)
	}
	if strings.Contains(printed, "OUTSIDESECRET") {
		t.Errorf("the preview printed the linked file's text:\n%s", printed)
	}
}

// An output folder linked out of the repository by a link the user made
// is the folder they chose: a file link inside it may lead within it,
// not elsewhere, as in a tool's own folder.
func TestImport_JudgesFileLinksInAnOutputFolderLinkedOutside(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		refused      bool
	}{
		{name: "a link within the linked folder", target: "real.md"},
		{name: "a link out of the linked folder", target: filepath.Join("..", "else", "priv.md"), refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [antigravity]\noutputs:\n  antigravity:\n    agents-dir: myagents\n")
				writeFile(t, filepath.Join(outside, "agents", "real.md"), "---\nname: real\ndescription: real\n---\nReal.\n")
				writeFile(t, filepath.Join(outside, "else", "priv.md"), "---\nname: priv\ndescription: private\n---\nOUTSIDESECRET\n")
				testutil.SymlinkOrSkip(t, tc.target, filepath.Join(outside, "agents", "alias.md"))
				testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "myagents"), filepath.Join(outside, "agents")), filepath.Join(root, "myagents"))
			}, "antigravity")
			if tc.refused {
				if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), filepath.Join("myagents", "alias.md")) {
					t.Fatalf("the import ends with %v, want a refusal naming myagents/alias.md", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("want the link within the linked folder imported, got %v", err)
			}
		})
	}
}

// The folder above a file setting is not one an importer reads, so a
// file link elsewhere in it is not judged.
func TestImport_LeavesFileLinksBesideAFileSettingAlone(t *testing.T) {
	_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [antigravity]\noutputs:\n  antigravity:\n    rules-file: docs/RULES.md\n")
		writeFile(t, filepath.Join(root, "docs", "RULES.md"), "# Rules\n\n## One\nUse plain words.\n")
		writeFile(t, filepath.Join(root, ".env"), "TOKEN=x\n")
		writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
		testutil.SymlinkOrSkip(t, filepath.Join("..", "..", ".env"), filepath.Join(root, "docs", "examples", "env.sample"))
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "rules beside an example link")
	}, "antigravity")
	if err != nil {
		t.Fatalf("want the import to pass, got %v", err)
	}
}

// In a monorepo an output folder can link to a folder beside the project;
// a file link inside that folder that stays inside it still imports, as
// it does in a tool's own folder.
func TestImport_ReadsAFileLinkInsideAnOutputFolderLinkedBesideTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder links need privileges on Windows")
	}
	silence(t)
	isolateGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	gitInit(t, repo)
	project := filepath.Join(repo, "app")
	writeFile(t, filepath.Join(project, config.ConfigFileName), "version: 1\ntargets: [antigravity]\noutputs:\n  antigravity:\n    agents-dir: myagents\n")
	writeFile(t, filepath.Join(repo, "shared", "real.md"), "---\nname: real\ndescription: real\n---\nReal.\n")
	testutil.SymlinkOrSkip(t, "real.md", filepath.Join(repo, "shared", "alias.md"))
	testutil.SymlinkOrSkip(t, filepath.Join("..", "shared"), filepath.Join(project, "myagents"))
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "shared agents")
	testutil.Chdir(t, project)
	if out, err := runCLI(t, "import", "antigravity"); err != nil {
		t.Fatalf("want both agents imported, got %v\n%s", err, out)
	}
	for _, name := range []string{"real.md", "alias.md"} {
		if _, err := os.Stat(filepath.Join(project, ".agnostic-ai", "agents", name)); err != nil {
			t.Errorf("want %s imported: %v", name, err)
		}
	}
}
