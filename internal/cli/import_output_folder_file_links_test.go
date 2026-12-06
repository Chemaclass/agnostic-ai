package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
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
			printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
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
			if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), filepath.Join(tc.folder, tc.file)) || !strings.Contains(err.Error(), tc.want) {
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
