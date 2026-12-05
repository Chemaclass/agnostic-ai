//go:build !windows

package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// readOnlyLayouts are projects with a folder or file the user cannot
// write. Each sets modes last, the deepest path first.
var readOnlyLayouts = []struct {
	name, tool string
	files      map[string]string
	modes      map[string]fs.FileMode
	// syncWrites is set when `use` stops in its sync, whose plan does
	// not try its writes (#4657).
	syncWrites bool
}{
	{name: "rules folder", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/rules/keep.md": "Keep.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/rules": 0o500}},
	{name: "spec folder", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/rules/keep.md": "Keep.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai": 0o500}},
	{name: "skills folder", tool: "claude",
		files: map[string]string{".claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody.\n", ".agnostic-ai/skills/keep/SKILL.md": "---\nname: keep\ndescription: d\n---\nKeep.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/skills": 0o500}},
	{name: "overlays folder", tool: "codex",
		files: map[string]string{".codex/config.toml": "model = \"o3\"\n", ".agnostic-ai/overlays/keep.toml": "k\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/overlays": 0o500}},
	{name: "spec file the import replaces", tool: "claude",
		files: map[string]string{".claude/rules/keep.md": "New.\n", ".agnostic-ai/rules/keep.md": "Old.\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/rules/keep.md": 0o400}},
	{name: "instructions file the import writes", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".agnostic-ai/AGNOSTIC_AI.md": "# Old\n", "CLAUDE.md": "# New\n"},
		modes: map[string]fs.FileMode{".agnostic-ai/AGNOSTIC_AI.md": 0o400}},
	{name: "project folder", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n"},
		modes: map[string]fs.FileMode{".": 0o500}},
	{name: "gitignore", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n", ".gitignore": "x\n"},
		modes: map[string]fs.FileMode{".gitignore": 0o400}},
	{name: "config file", tool: "claude",
		files: map[string]string{".claude/rules/x.md": "Rule x\n"},
		modes: map[string]fs.FileMode{config.ConfigFileName: 0o400}},
	{name: "tool folder the sync writes", tool: "claude", syncWrites: true,
		files: map[string]string{".claude/rules/x.md": "Rule x\n"},
		modes: map[string]fs.FileMode{".claude/rules": 0o500, ".claude": 0o500}},
}

// buildReadOnlyLayout writes a layout under root and makes its paths
// read-only, opening them up again when the test ends.
func buildReadOnlyLayout(t *testing.T, root string, files map[string]string, modes map[string]fs.FileMode) {
	t.Helper()
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	for rel, body := range files {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	paths := make([]string, 0, len(modes))
	for rel := range modes {
		paths = append(paths, rel)
	}
	sort.Slice(paths, func(i, j int) bool { return strings.Count(paths[i], "/") > strings.Count(paths[j], "/") })
	for _, rel := range paths {
		at := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.Chmod(at, modes[rel]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(at, 0o700) })
	}
}

func TestImportPreview_EndsAsTheImportOnAPathItCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	for _, tc := range readOnlyLayouts {
		t.Run(tc.name, func(t *testing.T) {
			previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				buildReadOnlyLayout(t, root, tc.files, tc.modes)
			}, tc.tool)
		})
	}
}

func TestUseDryRun_EndsAsTheRealRunOnAPathItCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	for _, tc := range readOnlyLayouts {
		t.Run(tc.name, func(t *testing.T) {
			if tc.syncWrites {
				t.Skip("the sync plan does not try its writes (#4657)")
			}
			var errs [2]error
			var outs [2]string
			for i, args := range [][]string{{"use", tc.tool, "--dry-run"}, {"use", tc.tool}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				buildReadOnlyLayout(t, root, tc.files, tc.modes)
				outs[i], errs[i] = useOutput(t, args...)
				if errs[i] != nil {
					// The dry run leaves out what the real run undoes on the way out.
					if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
						errs[i] = note.err
					}
					errs[i] = errors.New(rootless(errs[i].Error(), root, ""))
				}
			}
			if (errs[0] == nil) != (errs[1] == nil) || (errs[0] != nil && errs[0].Error() != errs[1].Error()) {
				t.Errorf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
			}
		})
	}
}
