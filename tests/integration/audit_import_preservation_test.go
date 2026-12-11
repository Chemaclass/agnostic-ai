package integration

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claudehooks"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestZedImportAndSync_PreservesWorktreeCommandForClaude(t *testing.T) {
	dir := t.TempDir()
	const tasksPath = ".zed/tasks.json"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml": "version: 1\ntargets: [zed, claude]\nbuiltins: []\noutputs:\n  zed:\n    tasks-file: .zed/tasks.json\n",
		tasksPath:          `[{"label":"prepare","command":"echo","args":["two words","","end"],"hooks":["create_worktree"]}]`,
	})
	runNativeProjectFixture(t, dir, "import", "zed")
	must(t, os.Remove(filepath.Join(dir, tasksPath)))
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "lint")

	tasks := readNativeProjectJSON[[]struct {
		Command string
		Args    []string
		Hooks   []string
	}](t, dir, tasksPath)
	if len(tasks) != 1 || tasks[0].Command != "echo" ||
		!slices.Equal(tasks[0].Args, []string{"two words", "", "end"}) ||
		!slices.Equal(tasks[0].Hooks, []string{"create_worktree"}) {
		t.Errorf("Zed worktree task = %+v", tasks)
	}

	settings := readNativeProjectJSON[struct {
		Hooks map[string][]claudehooks.Group
	}](t, dir, ".claude/settings.json")
	groups := settings.Hooks["WorktreeCreate"]
	if len(groups) != 1 || len(groups[0].Hooks) != 1 {
		t.Fatalf("Claude WorktreeCreate matches = %+v, want one command", groups)
	}
	if got, want := groups[0].Hooks[0].Command, "echo 'two words' '' 'end'"; got != want {
		t.Errorf("Claude worktree command = %q, want %q", got, want)
	}
}

func TestTraeImportAndSync_ImportsCommandsFromLinkedProjectFolder(t *testing.T) {
	dir := t.TempDir()
	const native = ".trae/commands"
	const flat = "status.md"
	const nested = "team/build.md"
	const flatText = "---\nname: status\n---\n\nRead the status fixture.\n"
	const nestedText = "---\nname: team-build\n---\n\nRead the nested command fixture.\n"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":          "version: 1\ntargets: [trae]\nbuiltins: []\n",
		"native-commands/" + flat:   flatText,
		"native-commands/" + nested: nestedText,
	})
	link := filepath.Join(dir, native)
	testutil.SymlinkOrSkip(t, filepath.Join("..", "native-commands"), link)
	out := runNativeProjectFixture(t, dir, "import", "trae", "--dry-run", "--diff")
	if !strings.Contains(out, "Read the nested command fixture.") {
		t.Errorf("preview did not include the nested command:\n%s", out)
	}
	runNativeProjectFixture(t, dir, "import", "trae")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/commands", flat), "Read the status fixture.")
	assertContains(t, filepath.Join(dir, ".agnostic-ai/commands", nested), "command-file: "+nested, "Read the nested command fixture.")

	must(t, os.Remove(link))
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "sync", "--check", "--gitignore", "off")
	runNativeProjectFixture(t, dir, "lint")
	assertContains(t, filepath.Join(dir, native, flat), "Read the status fixture.")
	assertContains(t, filepath.Join(dir, native, nested), "Read the nested command fixture.")
}
