package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const trackedOutsideMarker = "Private text from outside the repository."

// A named import refuses a native folder it reaches through a link the
// repository tracks and that leads outside the repository, unless the
// user-level config lists the folder; a link the repository does not
// track still imports, and the project's own list counts for nothing. The preview ends as the import does (#4811).
func TestImport_RefusesATrackedLinkOutsideTheRepository(t *testing.T) {
	layouts := []struct {
		name  string
		tool  string
		link  string
		build func(t *testing.T, root, outside string)
	}{
		{name: "tool folder", tool: "claude", link: ".claude", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
			writeFile(t, filepath.Join(outside, "claude", "rules", "private.md"), trackedOutsideMarker+"\n")
			testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, ".claude"), filepath.Join(outside, "claude")), filepath.Join(root, ".claude"))
		}},
		{name: "output folder setting", tool: "copilot", link: "lnk", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\noutputs:\n  copilot:\n    skills-dir: lnk\n")
			writeFile(t, filepath.Join(root, ".github", "copilot-instructions.md"), "# Copilot\n")
			writeFile(t, filepath.Join(outside, "skills", "private-skill", "SKILL.md"), "---\nname: private-skill\ndescription: d\n---\n"+trackedOutsideMarker+"\n")
			testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "lnk"), filepath.Join(outside, "skills")), filepath.Join(root, "lnk"))
		}},
		{name: "folder above a file setting", tool: "antigravity", link: "lnk", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\noutputs:\n  antigravity:\n    rules-file: lnk/rules.md\n")
			writeFile(t, filepath.Join(root, ".agent", "keep"), "")
			writeFile(t, filepath.Join(outside, "rules.md"), "# T\n\n## Private\n"+trackedOutsideMarker+"\n")
			testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "lnk"), outside), filepath.Join(root, "lnk"))
		}},
		{name: "folder below a folder setting", tool: "grok", link: "gk/hooks", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\noutputs:\n  grok:\n    dir: gk\n")
			writeFile(t, filepath.Join(outside, "hooks", "h.json"), `{"hooks":{"PreToolUse":[{"matcher":"x","hooks":[{"type":"command","command":"echo private"}]}]}}`)
			if err := os.MkdirAll(filepath.Join(root, "gk"), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "gk", "hooks"), filepath.Join(outside, "hooks")), filepath.Join(root, "gk", "hooks"))
		}},
	}
	for _, l := range layouts {
		for _, mode := range []string{"tracked", "untracked", "tracked and allowed", "tracked and listed in the project file"} {
			t.Run(l.name+"/"+mode, func(t *testing.T) {
				withoutUserAllowList(t)
				printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					l.build(t, root, outside)
					if mode != "untracked" {
						git(t, root, "add", l.link)
						git(t, root, "commit", "-q", "-m", "link")
					}
					switch mode {
					case "tracked and allowed":
						allowInUserConfig(t, outside)
					case "tracked and listed in the project file":
						writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+outside+"]\n")
					}
				}, l.tool)
				if mode == "tracked and listed in the project file" {
					if err == nil || !strings.Contains(err.Error(), "the repository commits it as a link") || strings.Contains(err.Error(), config.LocalOverrideFileName) || !strings.Contains(err.Error(), projectfs.UserOutsideFoldersFile()) {
						t.Fatalf("the import ends with %v, want the tracked link refusal naming only the user-level file\n%s", err, printed)
					}
					return
				}
				if mode == "tracked" {
					if err == nil || !strings.Contains(err.Error(), "the repository commits it as a link") {
						t.Fatalf("the import ends with %v, want the tracked link refusal\n%s", err, printed)
					}
					if !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
						t.Errorf("the refusal does not name %s: %v", projectfs.OutsideFoldersKey, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("the import stops: %v\n%s", err, printed)
				}
			})
		}
	}
}

// A tracked link that stays inside the repository imports.
func TestImport_FollowsATrackedLinkInsideTheRepository(t *testing.T) {
	_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		writeFile(t, filepath.Join(root, "shared", "claude", "rules", "kept.md"), "Kept rule.\n")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, ".claude"), filepath.Join(root, "shared", "claude")), filepath.Join(root, ".claude"))
		git(t, root, "add", ".claude", "shared")
		git(t, root, "commit", "-q", "-m", "link")
	}, "claude")
	if err != nil {
		t.Fatalf("the import stops: %v", err)
	}
	if _, err := os.Stat(filepath.Join(".agnostic-ai", "rules", "kept.md")); err != nil {
		t.Errorf("the rule was not imported: %v", err)
	}
}

// A link committed in a repository nested in the project, such as a
// dotfiles clone, is that repository's: the project's import follows it
// through a tool folder link the project does not track.
func TestImport_FollowsALinkANestedRepositoryTracks(t *testing.T) {
	withoutUserAllowList(t)
	_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "init")
		writeFile(t, filepath.Join(outside, "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nOutside skill.\n")
		dot := filepath.Join(root, "dot")
		gitInit(t, dot)
		writeFile(t, filepath.Join(dot, "claude", "x.md"), "r\n")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(dot, "claude", "skills"), filepath.Join(outside, "skills")), filepath.Join(dot, "claude", "skills"))
		git(t, dot, "add", "-A")
		git(t, dot, "commit", "-q", "-m", "dotfiles")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, ".claude"), filepath.Join(dot, "claude")), filepath.Join(root, ".claude"))
	}, "claude")
	if err != nil {
		t.Fatalf("the import stops on a link only the nested repository tracks: %v", err)
	}
	if _, err := os.Stat(filepath.Join(".agnostic-ai", "skills", "s", "SKILL.md")); err != nil {
		t.Errorf("the skill was not imported: %v", err)
	}
}

// A submodule's content is the project's choice: a link the submodule
// commits counts as the project's.
func TestImport_RefusesALinkASubmoduleTracks(t *testing.T) {
	withoutUserAllowList(t)
	_, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		writeFile(t, filepath.Join(outside, "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\n"+trackedOutsideMarker+"\n")
		sub := filepath.Join(root, ".claude")
		gitInit(t, sub)
		writeFile(t, filepath.Join(sub, "x.md"), "r\n")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(sub, "skills"), filepath.Join(outside, "skills")), filepath.Join(sub, "skills"))
		git(t, sub, "add", "-A")
		git(t, sub, "commit", "-q", "-m", "sub")
		git(t, root, "add", ".claude", config.ConfigFileName)
		git(t, root, "commit", "-q", "-m", "submodule")
	}, "claude")
	if err == nil || !strings.Contains(err.Error(), "the repository commits it as a link") {
		t.Fatalf("the import ends with %v, want the tracked link refusal", err)
	}
}

// A repository cannot hide a link below an output folder behind many
// files.
func TestImport_RefusesATrackedLinkBelowManyFiles(t *testing.T) {
	withoutUserAllowList(t)
	_, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\noutputs:\n  grok:\n    dir: gk\n")
		for i := range 2000 + 1 {
			writeFile(t, filepath.Join(root, "gk", "aaa", fmt.Sprintf("f%d", i)), "")
		}
		writeFile(t, filepath.Join(outside, "hooks", "h.json"), `{"hooks":{"PreToolUse":[{"matcher":"x","hooks":[{"type":"command","command":"echo private"}]}]}}`)
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "gk", "hooks"), filepath.Join(outside, "hooks")), filepath.Join(root, "gk", "hooks"))
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "padding")
	}, "grok")
	if err == nil || !strings.Contains(err.Error(), "the repository commits it as a link") {
		t.Fatalf("the import ends with %v, want the tracked link refusal", err)
	}
}

// A folder link that stays inside the repository cannot hide a link
// outside it behind many files.
func TestImport_RefusesATrackedLinkBelowManyFilesInALinkedFolder(t *testing.T) {
	withoutUserAllowList(t)
	_, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		tools := filepath.Join(root, "tools", "claude")
		for i := range 2000 + 1 {
			writeFile(t, filepath.Join(tools, "aaa", fmt.Sprintf("f%d", i)), "")
		}
		writeFile(t, filepath.Join(outside, "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\n"+trackedOutsideMarker+"\n")
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(tools, "skills"), filepath.Join(outside, "skills")), filepath.Join(tools, "skills"))
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, ".claude"), tools), filepath.Join(root, ".claude"))
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "padding")
	}, "claude")
	if err == nil || !strings.Contains(err.Error(), "the repository commits it as a link") {
		t.Fatalf("the import ends with %v, want the tracked link refusal", err)
	}
}

// An output folder linked to a folder inside the repository is read
// through the link, so a link below its target counts too.
func TestImport_RefusesATrackedLinkBelowALinkedOutputFolder(t *testing.T) {
	withoutUserAllowList(t)
	_, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\noutputs:\n  grok:\n    dir: gk\n")
		writeFile(t, filepath.Join(root, "tools", "g", "keep"), "")
		writeFile(t, filepath.Join(outside, "hooks", "h.json"), `{"hooks":{"PreToolUse":[{"matcher":"x","hooks":[{"type":"command","command":"echo private"}]}]}}`)
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "tools", "g", "hooks"), filepath.Join(outside, "hooks")), filepath.Join(root, "tools", "g", "hooks"))
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, "gk"), filepath.Join(root, "tools", "g")), filepath.Join(root, "gk"))
		git(t, root, "add", "-A")
		git(t, root, "commit", "-q", "-m", "linked output folder")
	}, "grok")
	if err == nil || !strings.Contains(err.Error(), "the repository commits it as a link") {
		t.Fatalf("the import ends with %v, want the tracked link refusal", err)
	}
}
