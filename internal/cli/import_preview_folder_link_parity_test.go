package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The preview copy holds each folder link of the project as a link, so
// every walk, link check and inside-the-project check answers there as
// in the project: the plan holds what the import writes, no text it does
// not read, and stops where the import stops (#4597).
func TestImportPreview_MatchesTheImportAtEachFolderLink(t *testing.T) {
	cases := []struct {
		name, source, config string
		// links maps a link to its target and files a path to its text,
		// below the outside folder, or below the project when it starts
		// with "ignored/" or a dot.
		links map[string]string
		files map[string]string
	}{
		{name: "rules folder linked out", source: "claude",
			links: map[string]string{".claude/rules": "rules"},
			files: map[string]string{"rules/x.md": "Outside rule. " + linkedMarker + "\n"}},
		{name: "cursor rules linked out", source: "cursor",
			links: map[string]string{".cursor/rules": "mdc"},
			files: map[string]string{"mdc/x.mdc": "---\nalwaysApply: true\n---\nOutside. " + linkedMarker + "\n"}},
		{name: "folder in a rules folder linked out", source: "claude",
			links: map[string]string{".claude/rules/team": "rules"},
			files: map[string]string{"rules/x.md": "Outside rule. " + linkedMarker + "\n", ".claude/rules/own.md": "Own rule.\n"}},
		{name: "configured rules folder linked out", source: "windsurf", config: "outputs:\n  windsurf:\n    rules-dir: docs/rules\n",
			links: map[string]string{"docs/rules": "rules"},
			files: map[string]string{"rules/w.md": "Outside rule. " + linkedMarker + "\n"}},
		{name: "configured rules folder linked to an ignored folder", source: "windsurf", config: "outputs:\n  windsurf:\n    rules-dir: docs/rules\n",
			links: map[string]string{"docs/rules": "ignored/rules"},
			files: map[string]string{"ignored/rules/w.md": "Ignored rule. " + linkedMarker + "\n"}},
		{name: "cline rules folder linked out", source: "cline",
			links: map[string]string{".clinerules": "clinerules"},
			files: map[string]string{"clinerules/r.md": "Outside rule. " + linkedMarker + "\n"}},
		{name: "skill assets linked out", source: "claude",
			links: map[string]string{".claude/skills/s/assets": "assets"},
			files: map[string]string{".claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nSkill.\n", "assets/a.md": "Outside asset. " + linkedMarker + "\n"}},
		{name: "folder link named like an agent", source: "claude",
			links: map[string]string{".claude/agents/x.md": "agentdir"},
			files: map[string]string{"agentdir/inner.md": "Outside. " + linkedMarker + "\n"}},
		{name: "folder link named like a cursor rule", source: "cursor",
			links: map[string]string{".cursor/rules/z.mdc": "mdcdir"},
			files: map[string]string{"mdcdir/inner.md": "Outside. " + linkedMarker + "\n"}},
		{name: "folder link named like a command", source: "claude",
			links: map[string]string{".claude/commands/y.md": "cmddir"},
			files: map[string]string{"cmddir/inner.md": "Outside. " + linkedMarker + "\n"}},
		{name: "folder link named like a copilot instruction", source: "copilot",
			links: map[string]string{".github/instructions/q.instructions.md": "qdir"},
			files: map[string]string{"qdir/inner.md": "Outside. " + linkedMarker + "\n"}},
		{name: "tool folder linked out beside a shared rules folder", source: "claude",
			links: map[string]string{".claude": "claude"},
			files: map[string]string{"claude/rules/c.md": "Outside claude rule.\n", ".agents/rules/r.md": "Shared rule.\n"}},
		{name: "copilot tool folder linked out", source: "copilot",
			links: map[string]string{".github": "gh"},
			files: map[string]string{"gh/copilot-instructions.md": "Outside copilot notes.\n", "gh/instructions/a.instructions.md": "---\napplyTo: \"**\"\n---\nOutside instruction.\n"}},
		{name: "junie tool folder linked out", source: "junie",
			links: map[string]string{".junie": "linked"},
			files: map[string]string{"linked/AGENTS.md": "Outside junie notes.\n"}},
		{name: "spec folder linked out", source: "codex",
			links: map[string]string{".agnostic-ai": "specs"},
			files: map[string]string{"specs/AGNOSTIC_AI.md": "# Old\n", ".codex/prompts/p.md": "A prompt.\n"}},
		{name: "kimi agents folder linked out", source: "kimi", config: "outputs:\n  kimi:\n    agents-dir: tools/kagents\n",
			links: map[string]string{"tools/kagents": "agents"},
			files: map[string]string{"agents/a.yaml": "version: 1\nagent:\n  name: a\n  system_prompt_path: ./a.md\n", "agents/a.md": "Agent a.\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			printed, _ := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n"+tc.config)
				writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
				place := func(rel string) string {
					if strings.HasPrefix(rel, "ignored/") || strings.HasPrefix(rel, ".") {
						return filepath.Join(root, filepath.FromSlash(rel))
					}
					return filepath.Join(outside, filepath.FromSlash(rel))
				}
				for rel, body := range tc.files {
					writeFile(t, place(rel), body)
				}
				for link, target := range tc.links {
					at := filepath.Join(root, filepath.FromSlash(link))
					if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(place(target), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, relativeTo(t, at, place(target)), at)
				}
			}, tc.source)
			if strings.Contains(printed, linkedMarker) {
				t.Errorf("the preview printed text from behind a link the import does not read:\n%s", printed)
			}
		})
	}
}
