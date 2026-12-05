package cli

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const previewSkillLinkSpec = "---\nname: s\ndescription: A skill\n---\nBody.\n"

// previewSkillLinkProject is a committed project with a plain skill folder s.
func previewSkillLinkProject(t *testing.T, tool string) (root, outside string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	root, _ = useDryRunProject(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: ["+tool+"]\n")
	writeFile(t, filepath.Join(root, ".gitignore"), "private/\n")
	return root, t.TempDir()
}

// The real run copies only the regular files in a skill folder, so a
// link there is left out. The preview copy holds such a link as a plain
// file when it leads into a folder the copy leaves out (#4604).
func TestUseDryRun_LeavesOutALinkedSkillAssetAsTheRealRun(t *testing.T) {
	for _, c := range []struct{ label, where string }{{"ignored folder", "private"}, {"outside the project", "outside"}} {
		label, where := c.label, c.where
		t.Run(label, func(t *testing.T) {
			root, outside := previewSkillLinkProject(t, "claude")
			target := filepath.Join(root, "private", "ref.md")
			if where == "outside" {
				target = filepath.Join(outside, "ref.md")
			}
			writeFile(t, target, linkedMarker+"\n")
			writeFile(t, filepath.Join(root, ".agnostic-ai/skills/s/SKILL.md"), previewSkillLinkSpec)
			writeFile(t, filepath.Join(root, ".agnostic-ai/skills/s/plain.md"), "Plain asset.\n")
			link := filepath.Join(root, ".agnostic-ai/skills/s/ref.md")
			testutil.SymlinkOrSkip(t, relativeTo(t, link, target), link)
			git(t, root, "add", "-f", ".agnostic-ai", config.ConfigFileName, ".gitignore")

			out := assertDryRunMatchesRealRun(t, root, "claude")

			if strings.Contains(out, "ref.md") || strings.Contains(out, linkedMarker) {
				t.Errorf("the plan lists the linked asset:\n%s", out)
			}
			if !strings.Contains(out, filepath.FromSlash(".claude/skills/s/plain.md")) {
				t.Errorf("the plan does not list the plain asset:\n%s", out)
			}
		})
	}
}

// A skill folder that is a link is not walked by the real run.
func TestUseDryRun_LeavesOutALinkedSkillFolderAsTheRealRun(t *testing.T) {
	for _, tool := range []string{"claude", "codex", "cursor"} {
		for _, c := range []struct{ label, where string }{{"ignored folder", "private"}, {"outside the project", "outside"}} {
			label, where := c.label, c.where
			t.Run(tool+"/"+label, func(t *testing.T) {
				root, outside := previewSkillLinkProject(t, tool)
				target := filepath.Join(root, "private", "s")
				if where == "outside" {
					target = filepath.Join(outside, "s")
				}
				writeFile(t, filepath.Join(target, "SKILL.md"), previewSkillLinkSpec)
				writeFile(t, filepath.Join(target, "ref.md"), linkedMarker+"\n")
				link := filepath.Join(root, ".agnostic-ai/skills/s")
				testutil.SymlinkOrSkip(t, relativeTo(t, link, target), link)
				git(t, root, "add", "-f", ".agnostic-ai", config.ConfigFileName, ".gitignore")

				out := assertDryRunMatchesRealRun(t, root, tool)

				if strings.Contains(out, "skills") || strings.Contains(out, linkedMarker) {
					t.Errorf("the plan lists the linked skill:\n%s", out)
				}
			})
		}
	}
}

// A link to a folder inside the project is kept as a link by the copy,
// so both runs already agreed.
func TestUseDryRun_PlansALinkedSkillFolderToATrackedFolderAsTheRealRun(t *testing.T) {
	root, _ := previewSkillLinkProject(t, "claude")
	writeFile(t, filepath.Join(root, "shared/s/SKILL.md"), previewSkillLinkSpec)
	link := filepath.Join(root, ".agnostic-ai/skills/s")
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "shared/s")), link)
	git(t, root, "add", "-f", ".")

	assertDryRunMatchesRealRun(t, root, "claude")
}

// Control: a plain skill with an asset previews as before.
func TestUseDryRun_PlansAPlainSkillWithAnAsset(t *testing.T) {
	root, _ := previewSkillLinkProject(t, "claude")
	writeFile(t, filepath.Join(root, ".agnostic-ai/skills/s/SKILL.md"), previewSkillLinkSpec)
	writeFile(t, filepath.Join(root, ".agnostic-ai/skills/s/ref.md"), "Reference.\n")
	git(t, root, "add", "-f", ".")

	out := assertDryRunMatchesRealRun(t, root, "claude")

	for _, want := range []string{".claude/skills/s/SKILL.md", ".claude/skills/s/ref.md"} {
		if !strings.Contains(out, filepath.FromSlash(want)) {
			t.Errorf("the plan does not list %s:\n%s", want, out)
		}
	}
}

// A personal skill that extends a shared one keeps the shared assets
// unless it ships assets of its own. A link is not one of its own, so
// the preview keeps the shared assets too.
func TestUseDryRun_KeepsTheSharedAssetsOfASkillThatShipsOnlyALink(t *testing.T) {
	root, _ := previewSkillLinkProject(t, "claude")
	writeFile(t, filepath.Join(root, "private/ref.md"), linkedMarker+"\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai/skills/s/SKILL.md"), previewSkillLinkSpec)
	writeFile(t, filepath.Join(root, ".agnostic-ai/skills/s/shared.md"), "Shared asset.\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai/local/skills/s/SKILL.md"), "---\ndescription: Mine\n---\n")
	link := filepath.Join(root, ".agnostic-ai/local/skills/s/ref.md")
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "private/ref.md")), link)
	git(t, root, "add", "-f", ".agnostic-ai", config.ConfigFileName, ".gitignore")

	out := assertDryRunMatchesRealRun(t, root, "claude")

	if strings.Contains(out, "ref.md") {
		t.Errorf("the plan lists the linked asset:\n%s", out)
	}
	if !strings.Contains(out, filepath.FromSlash(".claude/skills/s/shared.md")) {
		t.Errorf("the plan does not list the shared asset:\n%s", out)
	}
}
