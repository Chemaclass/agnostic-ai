package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImportZed_CommentsAndTrailingCommasMatchStrictJSON(t *testing.T) {
	binary := builtBinary(t)
	importAndSync := func(t *testing.T, tasks, settings string) [4]string {
		t.Helper()
		dir := t.TempDir()
		path := func(name string) string { return filepath.Join(dir, name) }
		run := func(args ...string) {
			t.Helper()
			cmd := exec.Command(binary, args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
		}
		must(t, os.WriteFile(path("agnostic-ai.yaml"), []byte(`version: 1
targets: [zed]
outputs:
  zed:
    tasks-file: .zed/tasks.json
`), 0o644))
		must(t, os.Mkdir(path(".zed"), 0o755))
		must(t, os.WriteFile(path(".zed/tasks.json"), []byte(tasks), 0o644))
		must(t, os.WriteFile(path(".zed/settings.json"), []byte(settings), 0o644))
		run("import", "zed")
		hook := readFile(t, path(".agnostic-ai/hooks/check.yaml"))
		mcp := readFile(t, path(".agnostic-ai/mcps/docs.yaml"))
		must(t, os.Remove(path(".zed/tasks.json")))
		must(t, os.Remove(path(".zed/settings.json")))
		run("sync", "--gitignore", "off")
		run("sync", "--check", "--gitignore", "off")
		return [4]string{hook, mcp, readFile(t, path(".zed/tasks.json")), readFile(t, path(".zed/settings.json"))}
	}

	strict := importAndSync(t,
		`[{"label":"check","command":"echo","args":["https://example.test/*path*/"],"hooks":["create_worktree"]}]`,
		`{"context_servers":{"docs":{"url":"https://example.test/mcp"}}}`)
	t.Run("Zed JSONC", func(t *testing.T) {
		commented := importAndSync(t, `[ // Project tasks
			/* Open the test URL. */
			{"label":"check","command":"echo","args":["https://example.test/*path*/",],"hooks":["create_worktree",],},
		]`, `{
			// Servers shared with the project.
			"context_servers": { /* Documentation */
				"docs": {"url":"https://example.test/mcp",},
			},
		}`)
		for i, path := range [4]string{".agnostic-ai/hooks/check.yaml", ".agnostic-ai/mcps/docs.yaml", ".zed/tasks.json", ".zed/settings.json"} {
			if commented[i] != strict[i] {
				t.Errorf("%s differs after importing JSONC:\n%s", path, unifiedDiffLines(strict[i], commented[i]))
			}
		}
	})
}
