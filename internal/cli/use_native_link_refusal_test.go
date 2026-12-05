//go:build !windows

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// useNativeLinkLayouts are native files the import reads that are links
// it refuses, with the tool that reads them (#4669).
var useNativeLinkLayouts = []struct {
	name, tool string
	build      func(t *testing.T)
}{
	{name: "instructions file linked into .git", tool: "claude", build: func(t *testing.T) {
		t.Helper()
		testutil.SymlinkOrSkip(t, filepath.Join(".git", "config"), "CLAUDE.md")
	}},
	{name: "skill file linked to an ignored file", tool: "claude", build: func(t *testing.T) {
		t.Helper()
		writeFile(t, ".gitignore", "ignored/\n")
		writeFile(t, "ignored/r.md", "Secret.\n")
		writeFile(t, ".claude/skills/s/SKILL.md", "---\nname: s\ndescription: d\n---\nBody.\n")
		writeFile(t, ".claude/skills/s/ok.md", "Ok.\n")
		testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "..", "ignored", "r.md"), ".claude/skills/s/ref.md")
	}},
	{name: "skill folder linked to an ignored folder", tool: "codex", build: func(t *testing.T) {
		t.Helper()
		writeFile(t, ".gitignore", "private/\n")
		writeFile(t, "private/s/SKILL.md", "---\nname: s\ndescription: d\n---\nBody.\n")
		if err := os.MkdirAll(".codex/skills", 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "private", "s"), ".codex/skills/s")
	}},
}

func TestUse_RefusesANativeLinkAsImportDoes(t *testing.T) {
	for _, tc := range useNativeLinkLayouts {
		t.Run(tc.name, func(t *testing.T) {
			var errs [3]error
			for i, args := range [][]string{{"import", tc.tool}, {"use", tc.tool}, {"use", tc.tool, "--dry-run"}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
				writeFile(t, "AGENTS.md", "# Notes\n")
				tc.build(t)
				_, errs[i] = useOutput(t, args...)
				// use names what it undid on a line of its own.
				if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
					errs[i] = note.err
				}
				if errs[i] != nil {
					errs[i] = errors.New(rootless(errs[i].Error(), root, root))
				}
				if args[0] == "use" && len(args) == 2 {
					if _, err := os.Stat(filepath.Join(root, ".agnostic-ai", "skills")); !os.IsNotExist(err) {
						t.Errorf("use wrote skills before it refused: %v", err)
					}
				}
			}
			if errs[0] == nil {
				t.Fatal("import passed the link")
			}
			for i, name := range []string{"use", "use --dry-run"} {
				if errs[i+1] == nil || errs[i+1].Error() != errs[0].Error() {
					t.Errorf("%s ends with %v, import with %v", name, errs[i+1], errs[0])
				}
			}
		})
	}
}
