package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A folder of installed packages in a native skill or rules folder is
// left out of the import, as the project walks leave it out, and the
// preview plans what the import writes (#4771).
func TestImport_LeavesOutInstalledPackagesInNativeFolders(t *testing.T) {
	const skill = "---\nname: s\ndescription: d\n---\nBody\n"
	cases := []struct {
		name, source string
		files        map[string]string
		// keeps is a spec path holding node_modules the import writes.
		keeps string
	}{
		{name: "claude skill", source: "claude", files: map[string]string{".claude/skills/s/SKILL.md": skill, ".claude/skills/s/run.sh": "#!/bin/sh\n", ".claude/skills/s/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "codex skill", source: "codex", files: map[string]string{".agents/skills/s/SKILL.md": skill, ".agents/skills/s/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "cursor skill", source: "cursor", files: map[string]string{".cursor/skills/s/SKILL.md": skill, ".cursor/skills/s/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "claude rules", source: "claude", files: map[string]string{".claude/rules/r.md": "Rule r\n", ".claude/rules/node_modules/pkg/index.md": "Package docs\n"}},
		{name: "cursor rules", source: "cursor", files: map[string]string{".cursor/rules/r.mdc": "---\nalwaysApply: true\n---\nRule r\n", ".cursor/rules/node_modules/pkg/x.mdc": "---\nalwaysApply: true\n---\nPackage rule\n"}},
		{name: "gemini commands", source: "gemini", files: map[string]string{".gemini/commands/c.toml": "description = \"c\"\nprompt = \"Do c\"\n", ".gemini/commands/node_modules/pkg/x.toml": "description = \"x\"\nprompt = \"Package\"\n"}},
		{name: "qwen commands", source: "qwen", files: map[string]string{".qwen/commands/c.md": "Do c\n", ".qwen/commands/node_modules/pkg/x.md": "Package\n"}},
		{name: "kiro agents", source: "kiro", files: map[string]string{".kiro/agents/a.md": "---\nname: a\ndescription: d\n---\nAgent a\n", ".kiro/agents/node_modules/pkg/x.md": "---\nname: x\ndescription: d\n---\nPackage\n"}},
		{name: "kimi agents", source: "kimi", files: map[string]string{".kimi-code/agents/a.md": "---\nname: a\ndescription: d\n---\nAgent a\n", ".kimi-code/agents/node_modules/pkg/x.md": "---\nname: x\ndescription: d\n---\nPackage\n"}},
		{name: "kimi agents beside a package readme", source: "kimi", files: map[string]string{".kimi-code/agents/a.md": "---\nname: a\ndescription: d\n---\nAgent a\n", ".kimi-code/agents/node_modules/pkg/README.md": "# Package\n"}},
		{name: "goose plugins", source: "goose", files: map[string]string{".goosehints": "Use pnpm.\n", ".agents/plugins/node_modules/skills/x/SKILL.md": "---\nname: x\ndescription: d\n---\nPackage skill\n"}},
		{name: "grok hook scripts", source: "grok", files: map[string]string{".grok/hook-scripts/node_modules/pkg/x.sh": "#!/bin/sh\n"}},
		{name: "windsurf rules", source: "windsurf", files: map[string]string{".windsurf/rules/r.md": "Rule r\n", ".windsurf/rules/node_modules/pkg/x.md": "Package rule\n"}},
		{name: "file named like the packages folder", source: "claude", files: map[string]string{".claude/skills/s/SKILL.md": skill, ".claude/skills/s/node_modules": "a file\n"}, keeps: ".agnostic-ai/skills/s/node_modules"},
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
			if tc.keeps != "" {
				if _, err := os.Stat(filepath.Join(project, tc.keeps)); err != nil {
					t.Errorf("the import left out %s: %v", tc.keeps, err)
				}
			}
			_ = filepath.WalkDir(filepath.Join(project, config.SourceBaseDir), func(path string, d os.DirEntry, err error) error {
				if err == nil && strings.Contains(filepath.ToSlash(path), "node_modules") && path != filepath.Join(project, tc.keeps) {
					t.Errorf("the import wrote %s", path)
				}
				return nil
			})
		})
	}
}

// Sync leaves a folder of installed packages in a spec skill out of the
// tool folders, and the dry run plans what the real run writes (#4777).
func TestUseDryRun_LeavesOutInstalledPackagesOfASpecSkill(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "AGENTS.md", "# Agents\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# Project\n")
	writeFile(t, ".agnostic-ai/skills/t/SKILL.md", "---\nname: t\ndescription: a test skill\n---\n\nBody.\n")
	writeFile(t, ".agnostic-ai/skills/t/run.sh", "#!/bin/sh\n")
	writeFile(t, ".agnostic-ai/skills/t/node_modules/p/i.js", "x\n")

	out := assertDryRunMatchesRealRun(t, dir, "claude")
	if !strings.Contains(out, filepath.Join(".claude", "skills", "t", "run.sh")) {
		t.Errorf("the plan leaves out the skill's own files:\n%s", out)
	}
	if strings.Contains(out, "node_modules") {
		t.Errorf("the plan copies installed packages:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "t", "node_modules")); err == nil {
		t.Error("the real run copied installed packages")
	}
}

// The notes an import prints name no file in a folder of installed
// packages, which the preview never sees (#4771).
func TestImport_NotesNoFileOfInstalledPackages(t *testing.T) {
	cases := []struct {
		source string
		files  map[string]string
	}{
		{source: "windsurf", files: map[string]string{".windsurf/rules/r.md": "Rule r\n", ".windsurf/rules/node_modules/pkg/x.md": "Package rule\n"}},
		{source: "qwen", files: map[string]string{"QWEN.md": "# Qwen\n", ".qwen/rules/node_modules/pkg/y.md": "Package rule\n"}},
		{source: "claude", files: map[string]string{"CLAUDE.md": "# Claude\n", ".claude/node_modules/pkg/z.md": "Package notes\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			isolateGit(t)
			root := t.TempDir()
			gitInit(t, root)
			testutil.Chdir(t, root)
			writeFile(t, config.ConfigFileName, "version: 1\ntargets: [windsurf, qwen, claude]\n")
			writeFile(t, "AGENTS.md", "# Notes\n")
			for p, text := range tc.files {
				writeFile(t, p, text)
			}
			var out string
			var err error
			printed := captureStderr(t, func() {
				out = captureStdout(t, func() {
					var o string
					o, err = runCLI(t, "import", tc.source)
					out = o
				}) + out
			})
			if err != nil {
				t.Fatalf("import %s: %v\n%s%s", tc.source, err, out, printed)
			}
			if text := out + printed; strings.Contains(text, "node_modules") {
				t.Errorf("the import names installed packages:\n%s", text)
			}
		})
	}
}
