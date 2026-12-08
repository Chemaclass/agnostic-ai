package integration

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/kimi"
	"github.com/chemaclass/agnostic-ai/internal/adapters/vibe"
	"github.com/chemaclass/agnostic-ai/internal/cli"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// goldenTargets lists every built-in adapter covered by snapshot golden tests.
var goldenTargets = []string{
	"codebuddy",

	"pi",
	"aider",
	"amp",
	"antigravity",
	"cline",
	"claude",
	"codex",
	"continue",
	"copilot",
	"crush",
	"cursor",
	"gemini",
	"qwen",
	"junie",
	"kiro",
	"opencode",
	"trae",
	"warp",
	"windsurf",
	"zed",
	"jules",
	"goose",
	"grok",
	"augment",
	"qoder",
	"openhands",
	"factory",
	"kilo",
	"ellipsis",
	"vibe",
	"kimi",
}

// TestGolden runs a sync against a shared fixture for each built-in target
// and compares the emitted files against committed golden snapshots.
//
// The fixture's settings spec is deliberately awkward. Its permission
// lists exercise the branches adapters disagree on rather than a policy
// anyone would write: a path-scoped rule, which most vendors' read and
// write tools have no matcher for; a prefix command rule; an exact
// command rule, which #887 used to drop on windsurf and leave the
// command unblocked; and an `ask` entry, which Augment has no
// permission type for. Permissions had no snapshot at all until #912,
// where the Augment importer drifted from the emitter unnoticed because
// each side was only ever tested against its own input.
//
// Two more rules and one agent field joined the fixture with #947,
// #951, and #953, each a case where one target's drop was invisible
// next to the others: an `mcp__` rule, which opencode dropped while
// kilo and windsurf wrote it; a bare `WebSearch`, which windsurf
// dropped alone; and `memory: project`, which only claude and junie
// carried. Reading one diff across all targets is what makes a lone
// drop stand out.
//
// The spec also carries two `x-<target>` keys that collide with a key
// the adapter writes itself, `x-factory.commandBlocklist` and
// `x-claude.permissions.deny`, so the snapshot holds the translated
// rules and the author's side by side. #966 shipped a hatch that
// replaced the whole key, deleting a deny tier in silence, and no
// snapshot moved. Two files here now do.
//
// Regenerate with: UPDATE_GOLDEN=1 go test ./tests/integration/ -run TestGolden
func TestGolden(t *testing.T) {
	for _, target := range goldenTargets {
		t.Run(target, func(t *testing.T) {
			runGolden(t, target)
		})
	}
}

func runGolden(t *testing.T, target string) {
	t.Helper()

	packageDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	dir := setupGoldenFixture(t)
	// Each snapshot is the target on its own. With every target
	// configured, a shared AGENTS.md would carry codex's rules block and
	// the rule files that block replaces would drop out (#1224).
	config := "version: 1\ntargets: [" + target + "]\n"
	if target == "codebuddy" {
		config += "outputs:\n  codebuddy:\n    root-mcp-file: .mcp.json\n"
	}
	if target == "grok" {
		config += "gitignore:\n  enabled: true\n  commit: [grok:instructions]\n"
	}
	if target == "goose" {
		config += "outputs:\n  goose:\n    mcp-file: .agents/plugins/agnostic-ai/.mcp.json\n"
	}
	if target == "kimi" {
		config += "outputs:\n  kimi:\n    conf-file: kimi-profile/config.toml\n"
	}
	if target == "zed" {
		config += "outputs:\n  zed:\n    tasks-file: .zed/tasks.json\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte(config), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	before := snapFiles(t, dir)
	testutil.Chdir(t, dir)

	root := cli.NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", target, "--gitignore=off"})
	if err := root.Execute(); err != nil {
		t.Fatalf("sync -t %s: %v", target, err)
	}

	output := diffSnaps(before, snapFiles(t, dir))
	// snapFiles uses filepath.ToSlash so all keys use forward slashes.
	delete(output, ".agnostic-ai/.sync-state")
	delete(output, ".agnostic-ai/.command-lock")

	expectedDir := filepath.Join(packageDir, "fixtures", "golden", target)

	if os.Getenv("UPDATE_GOLDEN") == "1" {
		updateGolden(t, expectedDir, output)
		return
	}

	compareGolden(t, expectedDir, output, target)
}

// snapFiles returns a map of relative path → content for every regular file
// under dir.
func snapFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return out
}

// diffSnaps returns entries from after that are new or changed relative to
// before.
func diffSnaps(before, after map[string]string) map[string]string {
	out := map[string]string{}
	for path, content := range after {
		if old, ok := before[path]; !ok || old != content {
			out[path] = content
		}
	}
	return out
}

// updateGolden writes output files into expectedDir, replacing any prior
// snapshot.
func updateGolden(t *testing.T, expectedDir string, output map[string]string) {
	t.Helper()
	if err := os.RemoveAll(expectedDir); err != nil {
		t.Fatalf("clean %s: %v", expectedDir, err)
	}
	for rel, content := range output {
		dst := filepath.Join(expectedDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(dst), err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
	t.Logf("golden updated: %s (%d files)", expectedDir, len(output))
}

// compareGolden checks that output matches the committed snapshot in
// expectedDir. Reports missing, extra, and mismatched files.
func compareGolden(t *testing.T, expectedDir string, output map[string]string, target string) {
	t.Helper()

	expected := map[string]string{}
	if _, err := os.Stat(expectedDir); os.IsNotExist(err) {
		t.Fatalf("no golden snapshot for %s; run: UPDATE_GOLDEN=1 go test ./tests/integration/ -run TestGolden/%s", target, target)
	}
	if err := filepath.WalkDir(expectedDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(expectedDir, path)
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		expected[filepath.ToSlash(rel)] = string(data)
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", expectedDir, err)
	}

	for rel, want := range expected {
		got, ok := output[rel]
		if !ok {
			t.Errorf("missing output file: %s", rel)
			continue
		}
		got, want = declaredHookCommands(target, got), declaredHookCommands(target, want)
		if got != want {
			t.Errorf("content mismatch: %s\n--- want ---\n%s\n--- got ---\n%s", rel, want, got)
		}
	}
	for rel := range output {
		if _, ok := expected[rel]; !ok {
			t.Errorf("unexpected output file: %s (run UPDATE_GOLDEN=1 to accept)", rel)
		}
	}
}

// setupGoldenFixture copies the committed fixture into a fresh temp dir and
// returns its path without changing the working directory.
func setupGoldenFixture(t *testing.T) string {
	t.Helper()

	src := filepath.Join("fixtures", "golden")
	dst := t.TempDir()

	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		// Skip the per-target expected snapshot directories.
		if rel == "agents-as-skills" {
			return fs.SkipDir
		}
		for _, tgt := range goldenTargets {
			if rel == tgt || len(rel) > len(tgt) && rel[:len(tgt)+1] == tgt+string(filepath.Separator) {
				return fs.SkipDir
			}
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		return os.WriteFile(target, data, 0o644)
	}); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	return dst
}

var tomlHookCommand = regexp.MustCompile(`(?m)^(\s*command = )("(?:[^"\\]|\\.)*")$`)

// declaredHookCommands reads each hook command back to the command the
// spec declared. On Windows, Vibe and Kimi Code write it as an encoded
// PowerShell script instead of a shell export, so the snapshot's
// commands compare as the commands they run.
func declaredHookCommands(target, content string) string {
	declared := map[string]func(string) string{"vibe": vibe.DeclaredHookCommand, "kimi": kimi.DeclaredHookCommand}[target]
	if runtime.GOOS != "windows" || declared == nil {
		return content
	}
	return tomlHookCommand.ReplaceAllStringFunc(content, func(line string) string {
		parts := tomlHookCommand.FindStringSubmatch(line)
		command, err := strconv.Unquote(parts[2])
		if err != nil {
			return line
		}
		return parts[1] + strconv.Quote(declared(command))
	})
}
