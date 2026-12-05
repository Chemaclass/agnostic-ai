//go:build !windows

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const useLinkTestConfig = "version: 1\ntargets: [gemini]\n"

// useNativeLinkLayouts are native files the import reads that are links
// it refuses (#4669). config is the project's agnostic-ai.yaml, none for
// a new project, and tool is the one use adds.
var useNativeLinkLayouts = []struct {
	name, tool, config string
	build              func(t *testing.T)
}{
	{name: "instructions file linked into .git", tool: "claude", config: useLinkTestConfig, build: linkClaudeIntoGit},
	{name: "instructions file linked into .git, new project", tool: "claude", build: linkClaudeIntoGit},
	{name: "instructions file linked into .git, new project adding another tool", tool: "gemini", build: linkClaudeIntoGit},
	{name: "instructions file linked into .git, tool already a target", tool: "claude", config: "version: 1\ntargets: [gemini, claude]\n", build: linkClaudeIntoGit},
	{name: "skill file linked to an ignored file", tool: "claude", config: useLinkTestConfig, build: func(t *testing.T) {
		t.Helper()
		writeFile(t, ".gitignore", "ignored/\n")
		writeFile(t, "ignored/r.md", "Secret.\n")
		writeFile(t, ".claude/skills/s/SKILL.md", "---\nname: s\ndescription: d\n---\nBody.\n")
		writeFile(t, ".claude/skills/s/ok.md", "Ok.\n")
		testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "..", "ignored", "r.md"), ".claude/skills/s/ref.md")
	}},
	{name: "skill folder linked to an ignored folder", tool: "codex", config: useLinkTestConfig, build: func(t *testing.T) {
		t.Helper()
		writeFile(t, ".gitignore", "private/\n")
		writeFile(t, "private/s/SKILL.md", "---\nname: s\ndescription: d\n---\nBody.\n")
		if err := os.MkdirAll(".codex/skills", 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "private", "s"), ".codex/skills/s")
	}},
}

func linkClaudeIntoGit(t *testing.T) {
	t.Helper()
	testutil.SymlinkOrSkip(t, filepath.Join(".git", "config"), "CLAUDE.md")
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
				// import needs a config; it reads the same files.
				config := tc.config
				if config == "" && args[0] == "import" {
					config = useLinkTestConfig
				}
				if config != "" {
					writeFile(t, "agnostic-ai.yaml", config)
				}
				writeFile(t, "AGENTS.md", "# Notes\n")
				tc.build(t)
				_, errs[i] = useOutput(t, args...)
				if errs[i] != nil {
					errs[i] = errors.New(rootless(errs[i].Error(), root, root))
				}
				if args[0] == "use" && len(args) == 2 {
					// The refusal comes before use changes the project.
					if config == "" {
						if _, err := os.Stat(filepath.Join(root, "agnostic-ai.yaml")); !os.IsNotExist(err) {
							t.Errorf("use left a config behind: %v", err)
						}
					} else if got := readFile(t, filepath.Join(root, "agnostic-ai.yaml")); got != config {
						t.Errorf("use changed the config to %q", got)
					}
					if _, err := os.Stat(filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md")); !os.IsNotExist(err) {
						t.Errorf("use wrote specs before it refused: %v", err)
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

// use checks links only when it imports: a run that imports nothing
// reads no tool file, so a shared instructions file linked from outside
// the project does not stop it.
func TestUse_PassesALinkedFileWhenItImportsNothing(t *testing.T) {
	for _, tc := range []struct{ name, config string }{
		{name: "existing project with the file unmanaged", config: "version: 1\ntargets: [claude]\nsync:\n  unmanaged: [CLAUDE.md]\n"},
		{name: "new project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, args := range [][]string{{"use", "gemini", "--dry-run"}, {"use", "gemini"}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				if tc.config != "" {
					writeFile(t, "agnostic-ai.yaml", tc.config)
				}
				writeFile(t, "AGENTS.md", "# Notes\n")
				shared := filepath.Join(t.TempDir(), "CLAUDE.md")
				writeFile(t, shared, "# Shared\n")
				testutil.SymlinkOrSkip(t, shared, "CLAUDE.md")
				if out, err := useOutput(t, args...); err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
			}
		})
	}
}
