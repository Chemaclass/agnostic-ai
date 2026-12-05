//go:build !windows

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// outsideLinkLayouts are projects holding a file that is a link out of
// the project at a place sync, the import or both read or write. Each
// preview must end as its real command does on the same project
// (#4606, #4628).
var outsideLinkLayouts = []struct {
	name, link string
	// native are files written first, project-relative.
	native map[string]string
}{
	{name: "spec rule", link: ".agnostic-ai/rules/x.md"},
	{name: "spec rule the import writes", link: ".agnostic-ai/rules/foo.md",
		native: map[string]string{".claude/rules/foo.md": "# Native rule\n"}},
	{name: "personal spec rule", link: ".agnostic-ai/local/rules/foo.md",
		native: map[string]string{"CLAUDE.md": "# Claude notes\n"}},
	{name: "agent", link: ".agnostic-ai/agents/a.md"},
	{name: "skill", link: ".agnostic-ai/skills/s/SKILL.md"},
	{name: "instructions file", link: ".agnostic-ai/AGNOSTIC_AI.md",
		native: map[string]string{"CLAUDE.md": "# Claude notes\n"}},
	{name: "codex overlay", link: ".agnostic-ai/overlays/codex.config.toml",
		native: map[string]string{".codex/config.toml": "model = \"o3\"\n"}},
	{name: "claude settings overlay", link: ".agnostic-ai/overlays/claude.settings.json",
		native: map[string]string{".claude/settings.json": "{\"model\": \"opus\"}\n"}},
	{name: "native instructions file", link: "CLAUDE.md"},
	{name: "native rule", link: ".claude/rules/r.md"},
	{name: "codex instructions file", link: "AGENTS.md"},
}

func buildOutsideLinkLayout(t *testing.T, root, outside, link string, native map[string]string) {
	t.Helper()
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
	if link != "AGENTS.md" {
		writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	}
	for rel, body := range native {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	secret := filepath.Join(outside, "x.md")
	writeFile(t, secret, linkedMarker+"\n")
	at := filepath.Join(root, filepath.FromSlash(link))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, at, secret), at)
}

func TestUseDryRun_EndsAsTheRealRunOnAFileLinkedOutOfTheProject(t *testing.T) {
	for _, tc := range outsideLinkLayouts {
		for _, tool := range []string{"claude", "codex"} {
			t.Run(tc.name+"/"+tool, func(t *testing.T) {
				if tc.link == ".claude/rules/r.md" && tool == "claude" {
					t.Skip("the sync plan does not try its writes through a link yet (#4657)")
				}
				var errs [2]error
				var outs [2]string
				for i, args := range [][]string{{"use", tool, "--dry-run"}, {"use", tool}} {
					root, _ := useDryRunProject(t)
					silence(t)
					isolateGit(t)
					gitInit(t, root)
					outside := t.TempDir()
					buildOutsideLinkLayout(t, root, outside, tc.link, tc.native)
					outs[i], errs[i] = useOutput(t, args...)
					if errs[i] != nil {
						if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
							errs[i] = note.err
						}
						errs[i] = errors.New(rootless(errs[i].Error(), root, outside))
					}
				}
				if strings.Contains(outs[0], linkedMarker) || (errs[0] != nil && strings.Contains(errs[0].Error(), linkedMarker)) {
					t.Errorf("the dry run prints the linked text:\n%s\n%v", outs[0], errs[0])
				}
				if (errs[0] == nil) != (errs[1] == nil) || (errs[0] != nil && errs[0].Error() != errs[1].Error()) {
					t.Errorf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
				}
			})
		}
	}
}

func TestImportPreview_EndsAsTheImportOnAFileLinkedOutOfTheProject(t *testing.T) {
	for _, tc := range outsideLinkLayouts {
		for _, tool := range []string{"claude", "codex"} {
			t.Run(tc.name+"/"+tool, func(t *testing.T) {
				printed, _ := previewAndImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					buildOutsideLinkLayout(t, root, outside, tc.link, tc.native)
				}, tool)
				if strings.Contains(printed, linkedMarker) {
					t.Errorf("the preview prints the linked text:\n%s", printed)
				}
			})
		}
	}
}
