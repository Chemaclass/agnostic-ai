package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A folder of installed packages in a native skill or rules folder is
// left out of the import, as the project walks leave it out, and the
// preview plans what the import writes (#4771).
func TestImport_LeavesOutInstalledPackagesInNativeFolders(t *testing.T) {
	const skill = "---\nname: s\ndescription: d\n---\nBody\n"
	cases := []struct {
		name, source string
		files        map[string]string
	}{
		{name: "claude skill", source: "claude", files: map[string]string{".claude/skills/s/SKILL.md": skill, ".claude/skills/s/run.sh": "#!/bin/sh\n", ".claude/skills/s/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "codex skill", source: "codex", files: map[string]string{".agents/skills/s/SKILL.md": skill, ".agents/skills/s/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "cursor skill", source: "cursor", files: map[string]string{".cursor/skills/s/SKILL.md": skill, ".cursor/skills/s/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "claude rules", source: "claude", files: map[string]string{".claude/rules/r.md": "Rule r\n", ".claude/rules/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "cursor rules", source: "cursor", files: map[string]string{".cursor/rules/r.mdc": "---\nalwaysApply: true\n---\nRule r\n", ".cursor/rules/node_modules/pkg/x.mdc": "---\nalwaysApply: true\n---\nPackage rule\n"}},
		{name: "copilot instructions", source: "copilot", files: map[string]string{".github/instructions/r.instructions.md": "---\napplyTo: \"**\"\n---\nRule r\n", ".github/instructions/node_modules/pkg/x.instructions.md": "---\napplyTo: \"**\"\n---\nPackage rule\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var project string
			_, err := previewAndImport(t, func(t *testing.T, root, _ string) {
				t.Helper()
				project = root
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				for p, text := range tc.files {
					writeFile(t, filepath.Join(root, p), text)
				}
			}, tc.source)
			if err != nil {
				t.Fatalf("the preview stops: %v", err)
			}
			_ = filepath.WalkDir(filepath.Join(project, config.SourceBaseDir), func(path string, d os.DirEntry, err error) error {
				if err == nil && strings.Contains(filepath.ToSlash(path), "node_modules") {
					t.Errorf("the import wrote %s", path)
				}
				return nil
			})
		})
	}
}
