package cli

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestUseDryRun_SnapshotLeavesOutTheProjectLock(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(defaultBaseDir, projectLockName)
	writeFile(t, filepath.Join(dir, lock), "held")
	writeFile(t, filepath.Join(dir, "nested", projectLockName), "project file")

	tree, err := snapshotPreviewTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tree[filepath.ToSlash(lock)]; ok {
		t.Error("snapshot includes the command's own lock")
	}
	if _, ok := tree["nested/"+projectLockName]; !ok {
		t.Error("snapshot missed a project file with the same name as the lock")
	}
}

func TestUseDryRun_LeavesOutTheLockInALinkedSpecDirectory(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, filepath.Join(dir, "specs", "AGNOSTIC_AI.md"), "# Project\n")
	testutil.SymlinkOrSkip(t, "specs", filepath.Join(dir, defaultBaseDir))
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")

	out, err := useOutput(t, "use", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s", err, out)
	}
	if strings.Contains(out, projectLockName) || strings.Contains(out, ".sync-state") || !strings.Contains(out, "would create CLAUDE.md") {
		t.Errorf("plan for a project with linked specs:\n%s", out)
	}
}

// useDryRunProject makes a project folder and a HOME of its own, and
// returns both.
func useDryRunProject(t *testing.T) (dir, home string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGNOSTIC_AI_HOME", "")
	return testutil.TempCwd(t), home
}

// useOutput runs the CLI with args and no terminal on standard input, and
// returns standard output, the summary log included.
func useOutput(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	var stdout string
	_ = captureStderr(t, func() {
		stdout = captureStdout(t, func() {
			prev, prevV := logOut, verbosity
			logOut = os.Stdout
			defer func() { logOut, verbosity = prev, prevV }()
			root := NewRootCmd("test")
			root.SetIn(strings.NewReader(""))
			root.SetOut(os.Stdout)
			root.SetErr(os.Stderr)
			root.SetArgs(args)
			err = root.Execute()
		})
	})
	return stdout, err
}

// useStateSnapshot is the project and HOME, every file and its bytes.
func useStateSnapshot(t *testing.T, dir, home string) [2]map[string]string {
	t.Helper()
	return [2]map[string]string{useSnapshot(t, dir), useSnapshot(t, home)}
}

func assertUnchanged(t *testing.T, before, after [2]map[string]string) {
	t.Helper()
	for i, name := range []string{"project", "HOME"} {
		if maps.Equal(before[i], after[i]) {
			continue
		}
		for path, data := range after[i] {
			if old, ok := before[i][path]; !ok {
				t.Errorf("dry run wrote %s in the %s", path, name)
			} else if old != data {
				t.Errorf("dry run changed %s in the %s", path, name)
			}
		}
		for path := range before[i] {
			if _, ok := after[i][path]; !ok {
				t.Errorf("dry run removed %s from the %s", path, name)
			}
		}
	}
}

func assertLines(t *testing.T, out string, want []string) {
	t.Helper()
	got := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if !slices.Equal(got, want) {
		t.Errorf("output lines differ\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A project with no agnostic-ai.yaml, Claude's instructions and one MCP
// server: the dry run plans the new config, the import and the first
// sync, and leaves the project and HOME as they were.
func TestUseDryRun_FreshProject(t *testing.T) {
	dir, home := useDryRunProject(t)
	writeFile(t, "CLAUDE.md", "# Hi\n\nUse tabs.\n")
	writeFile(t, ".mcp.json", `{"mcpServers":{"fs":{"command":"npx","args":["fs"]}}}`+"\n")
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "codex", "--dry-run")
	if err != nil {
		t.Fatalf("use codex --dry-run: %v\n%s", err, out)
	}

	assertLines(t, out, []string{
		"would create agnostic-ai.yaml with targets: claude, codex",
		"  would create .gitignore",
		"import plan:",
		"  would write " + filepath.FromSlash(".agnostic-ai/AGNOSTIC_AI.md"),
		"  would write " + filepath.FromSlash(".agnostic-ai/mcps/fs.yaml"),
		"dry-run: 2 files would be written",
		"sync plan:",
		"  would create " + filepath.FromSlash(".agents/skills/handoff/SKILL.md"),
		"  would create " + filepath.FromSlash(".claude/skills/handoff/SKILL.md"),
		"  would create " + filepath.FromSlash(".codex/config.toml"),
		"  would change .gitignore",
		"  would change .mcp.json",
		"  would create .worktreeinclude",
		"  would create AGENTS.md",
		"  would change CLAUDE.md",
		"✓ would sync 2 targets",
		"nothing was written; run agnostic-ai use codex to write this plan",
	})
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
}

// useSyncedCodexProject is a project that already syncs codex.
func useSyncedCodexProject(t *testing.T) (dir, home string) {
	t.Helper()
	dir, home = useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	return dir, home
}

// Adding a tool with nothing of its own to import to a project that
// syncs another: the dry run names the target it adds and the files the
// sync writes for it.
func TestUseDryRun_AddsAToolToAnExistingProject(t *testing.T) {
	dir, home := useSyncedCodexProject(t)
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "gemini", "--dry-run")
	if err != nil {
		t.Fatalf("use gemini --dry-run: %v\n%s", err, out)
	}

	assertLines(t, out, []string{
		"would add gemini to targets in agnostic-ai.yaml",
		"import plan: no tool config to import",
		"sync plan:",
		"  would create GEMINI.md",
		"✓ would sync 2 targets",
		"nothing was written; run agnostic-ai use gemini to write this plan",
	})
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
}

func TestUseDryRun_MCPCommandCandidatesUseConsumingProjectFiles(t *testing.T) {
	useSyncedCodexProject(t)
	writeFile(t, ".agnostic-ai/mcps/demo.yaml", importMCPCommandCandidates)
	writeFile(t, "node_modules/.bin/demo", "")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	out, err := useOutput(t, "use", "gemini", "--dry-run")
	if err != nil {
		t.Fatalf("use gemini --dry-run: %v\n%s", err, out)
	}
	if strings.Contains(filepath.ToSlash(out), ".codex/config.toml") {
		t.Errorf("adding Gemini should keep the selected command in Codex's config:\n%s", out)
	}
}

// useClaudeNativeFiles adds Claude's own config to a project.
func useClaudeNativeFiles(t *testing.T) {
	t.Helper()
	writeFile(t, ".claude/agents/rev.md", "---\nname: rev\ndescription: reviews\n---\nReview it.\n")
	writeFile(t, ".claude/rules/style.md", "---\ndescription: style\n---\nKeep it short.\n")
}

// Adding a tool whose own files are on disk: the dry run lists the specs
// the import writes in the shape `import --dry-run` prints, then the sync.
func TestUseDryRun_ImportsTheToolsNativeFiles(t *testing.T) {
	dir, home := useSyncedCodexProject(t)
	useClaudeNativeFiles(t)
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("use claude --dry-run: %v\n%s", err, out)
	}

	assertLines(t, out, []string{
		"would add claude to targets in agnostic-ai.yaml",
		"import plan:",
		"  would write " + filepath.FromSlash(".agnostic-ai/agents/rev.md"),
		"  would write " + filepath.FromSlash(".agnostic-ai/rules/style.md"),
		"dry-run: 2 files would be written",
		"sync plan:",
		"  would change " + filepath.FromSlash(".claude/agents/rev.md"),
		"  would change " + filepath.FromSlash(".claude/rules/style.md"),
		"  would create " + filepath.FromSlash(".codex/agents/rev.toml"),
		"  would change AGENTS.md",
		"  would create CLAUDE.md",
		"✓ would sync 2 targets",
		"nothing was written; run agnostic-ai use claude to write this plan",
	})
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
}

// useHandEditedProject syncs claude, then edits its instructions and
// its MCP file by hand.
func useHandEditedProject(t *testing.T) (dir, home string) {
	t.Helper()
	dir, home = useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".agnostic-ai/mcps/fs.yaml", "name: fs\ncommand: npx\nargs: [fs]\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, ".mcp.json", `{"mcpServers":{"fs":{"command":"npx","args":["fs"]},"x":{"command":"y"}}}`+"\n")
	data, err := os.ReadFile("CLAUDE.md")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "CLAUDE.md", string(data)+"hand\n")
	return dir, home
}

// A hand edit the sync writes over is kept as <file>.bak first, and the
// dry run says so.
func TestUseDryRun_NamesTheBackupOfAHandEdit(t *testing.T) {
	dir, home := useHandEditedProject(t)
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "codex", "--dry-run")
	if err != nil {
		t.Fatalf("use codex --dry-run: %v\n%s", err, out)
	}

	assertLines(t, out, []string{
		"would add codex to targets in agnostic-ai.yaml",
		"import plan: no tool config to import",
		"sync plan:",
		"  would create " + filepath.FromSlash(".codex/config.toml"),
		"  would change .mcp.json",
		"  would save the hand edit to .mcp.json as .mcp.json.bak",
		"  would create AGENTS.md",
		"  would change CLAUDE.md",
		"  would save the hand edit to CLAUDE.md as CLAUDE.md.bak",
		"✓ would sync 2 targets",
		"nothing was written; run agnostic-ai use codex to write this plan",
	})
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
}

// plannedPaths returns the paths a dry run says it would create, change,
// remove or write.
func plannedPaths(out string) []string {
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		for _, verb := range []string{"would create ", "would change ", "would remove ", "would write "} {
			if rest, ok := strings.CutPrefix(line, verb); ok && !strings.Contains(rest, " with targets: ") {
				paths = append(paths, filepath.ToSlash(rest))
			}
		}
		if rest, ok := strings.CutPrefix(line, "would create "); ok {
			if name, _, ok := strings.Cut(rest, " with targets: "); ok {
				paths = append(paths, name)
			}
		}
		if rest, ok := strings.CutPrefix(line, "would save the "); ok {
			if _, backup, ok := strings.Cut(rest, " as "); ok {
				paths = append(paths, filepath.ToSlash(backup))
			}
		}
		if rest, ok := strings.CutPrefix(line, "would move "); ok {
			if from, to, ok := strings.Cut(rest, " to "); ok {
				paths = append(paths, filepath.ToSlash(from), filepath.ToSlash(to))
			}
		}
		if strings.HasPrefix(line, "would add ") {
			paths = append(paths, "agnostic-ai.yaml")
		}
		if rest, ok := strings.CutPrefix(line, "would link "); ok {
			if link, _, ok := strings.Cut(rest, " to "); ok {
				paths = append(paths, filepath.ToSlash(link))
			}
		}
		if rest, ok := strings.CutPrefix(line, "would replace the link "); ok {
			if link, _, ok := strings.Cut(rest, " with "); ok {
				paths = append(paths, filepath.ToSlash(link))
			}
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// useRunChanges returns the paths whose bytes differ between two
// snapshots, leaving out the ledger and lock file, which the plan does
// not list.
func useRunChanges(before, after map[string]string) []string {
	var paths []string
	skip := func(path string) bool {
		path = filepath.ToSlash(path)
		return path == ".agnostic-ai/.sync-state" || path == ".agnostic-ai/.command-lock"
	}
	for path, data := range after {
		if old, ok := before[path]; (!ok || old != data) && !skip(path) && !strings.HasPrefix(data, "<dir") {
			paths = append(paths, filepath.ToSlash(path))
		}
	}
	for path, data := range before {
		if _, ok := after[path]; !ok && !strings.HasPrefix(data, "<dir") && !skip(path) {
			paths = append(paths, filepath.ToSlash(path))
		}
	}
	slices.Sort(paths)
	return paths
}

// The files a dry run lists are the files the real run then creates,
// changes or removes, in each of the three cases above.
func TestUseDryRun_MatchesTheRealRun(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T) string
		tool  string
	}{
		{"fresh project", func(t *testing.T) string {
			t.Helper()
			dir, _ := useDryRunProject(t)
			writeFile(t, "CLAUDE.md", "# Hi\n\nUse tabs.\n")
			writeFile(t, ".mcp.json", `{"mcpServers":{"fs":{"command":"npx","args":["fs"]}}}`+"\n")
			return dir
		}, "codex"},
		{"existing project", func(t *testing.T) string {
			t.Helper()
			dir, _ := useSyncedCodexProject(t)
			return dir
		}, "gemini"},
		{"native files", func(t *testing.T) string {
			t.Helper()
			dir, _ := useSyncedCodexProject(t)
			useClaudeNativeFiles(t)
			return dir
		}, "claude"},
		{"hand edits", func(t *testing.T) string {
			t.Helper()
			dir, _ := useHandEditedProject(t)
			return dir
		}, "codex"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := tc.setup(t)
			out, err := useOutput(t, "use", tc.tool, "--dry-run")
			if err != nil {
				t.Fatalf("use %s --dry-run: %v\n%s", tc.tool, err, out)
			}
			planned := plannedPaths(out)
			before := useSnapshot(t, dir)
			if real, err := useOutput(t, "use", tc.tool); err != nil {
				t.Fatalf("use %s: %v\n%s", tc.tool, err, real)
			}
			changed := useRunChanges(before, useSnapshot(t, dir))
			if !slices.Equal(planned, changed) {
				t.Errorf("the dry run planned\n  %s\nthe real run changed\n  %s\ndry run output:\n%s",
					strings.Join(planned, "\n  "), strings.Join(changed, "\n  "), out)
			}
		})
	}
}

// A use the real run would stop on: the dry run says it would fail and
// why, lists no writes, keeps the error's code, and writes nothing.
func TestUseDryRun_AFailingRunListsNoWrites(t *testing.T) {
	dir, home := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".claude/rules/x.md", "---\ndescription: theirs\n---\nOriginal.\n")
	writeFile(t, ".agnostic-ai/rules/x.md", "---\nname: x\ndescription: mine\n---\nDifferent.\n")
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "claude", "--dry-run")

	if err == nil {
		t.Fatalf("a dry run of a use that fails passed:\n%s", out)
	}
	if errs.CodeOf(err) != errs.CodeImportWouldReplace {
		t.Errorf("error code = %q, want %q: %v", errs.CodeOf(err), errs.CodeImportWouldReplace, err)
	}
	assertLines(t, out, []string{"dry-run: agnostic-ai use claude would fail; nothing was written"})
	if strings.Contains(err.Error(), "left claude out of targets") {
		t.Errorf("the dry run reports a rollback it never made: %v", err)
	}
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
}

// --quiet would hide the plan, which is all a dry run prints.
func TestUseDryRun_RefusesQuiet(t *testing.T) {
	dir, home := useDryRunProject(t)
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "codex", "--dry-run", "--quiet")

	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Fatalf("error code = %q, want %q: %v\n%s", errs.CodeOf(err), errs.CodeFlagConflict, err, out)
	}
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
}
