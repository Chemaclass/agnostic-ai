package importer

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/runout"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
	"github.com/chemaclass/agnostic-ai/internal/testutil/importtest"
)

const levelDefault = runout.LevelDefault

type runOutput = runout.Output[*adapters.Notes]

// The sink defeats dead-code elimination of benchmarked calls whose results
// are otherwise unused. An int sink avoids the interface boxing an `any`
// sink would add to the per-op allocation count.
var benchIntSink int

func writeBenchFile(tb testing.TB, path, content string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		tb.Fatalf("write %s: %v", path, err)
	}
}

// benchChdir switches into dir for the benchmark and restores the prior
// working directory on cleanup. The disk-backed sync paths resolve output
// paths relative to the working directory.
func benchChdir(b *testing.B, dir string) {
	b.Helper()
	b.Chdir(dir)
}

const overviewMarker = adapters.OverviewStartMarker

// generatedEntry marks body as a document sync wrote, the only kind of
// entry point import still slices into rules: a hand-written one imports
// whole as the shared body.
func generatedEntry(body string) string {
	return header.Line(header.FormatMarkdown) + "\n" + body
}

func findOneHookFile(t *testing.T, dir, prefix string) string {
	t.Helper()
	return testutil.FindOneHookFile(t, dir, prefix)
}

// rootSources returns a Sources value pointing at root-level kind dirs,
// matching the importer test fixtures.
func rootSources() config.Sources { return importtest.RootSources() }

func movedClaudeConfig(dir string) *config.Config {
	return &config.Config{Outputs: map[string]config.Output{"claude": {Dir: dir}}}
}

func names(entries []os.DirEntry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

func mustReadDir(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

const appEnvironmentTOML = importtest.AppEnvironmentTOML

const entrypointListFence = "- Example\n\n    ~~~\n    @AGENTS.md\n  ~~~\n\n"

const factoryRegexHooks = `{"PreToolUse": [{"matcher": "Execute", "commandRegex": "^git ", "hooks": [{"type": "command", "command": "./guard.sh"}]}]}`

func readDirNames(t *testing.T, dir string) []string {
	t.Helper()
	return testutil.ReadDirNames(t, dir)
}

func importTestOutput(stdout io.Writer) Output {
	return Output{
		Verbosity: runout.LevelDefault,
		Out:       stdout,
		Err:       os.Stderr,
		Notes:     adapters.NewNotes(os.Stderr),
	}
}

func newImportTestOutput() (*bytes.Buffer, Output) {
	buffer := &bytes.Buffer{}
	return buffer, importTestOutput(buffer)
}

func newImporterForTest(out Output) Importer {
	return Importer{Run: &ImportRun{Out: out}}
}

func newDefaultImportTestImporter() Importer {
	return newImporterForTest(importTestOutput(os.Stdout))
}

const (
	handSkill   = "---\nname: review\ndescription: Mine.\n---\nMine\n"
	nativeSkill = "---\nname: review\ndescription: Native.\n---\nNative\n"
)

// enterAs makes dir the working directory, spelled as given.
func enterAs(t *testing.T, dir string) {
	t.Helper()
	testutil.Chdir(t, dir)
	t.Setenv("PWD", dir)
	if wd, err := os.Getwd(); err != nil || wd != dir {
		t.Skipf("the working directory reads as %q, %v; want %q", wd, err, dir)
	}
}

// unimportableDetectedTarget returns a target `init` detects but
// `import` has no importer for. It skips the test when every detected
// target has gained an importer, since there is then nothing to skip.
func unimportableDetectedTarget(t *testing.T) (string, []string) {
	t.Helper()
	for _, name := range adapters.MarkedTargets() {
		if !IsKnownImportSource(name) {
			return name, adapters.TargetMarkers(name)
		}
	}
	t.Skip("every detected target has an importer")
	return "", nil
}

func readHookSpecs(t *testing.T, dir string) map[string]string {
	t.Helper()
	return testutil.ReadHookSpecs(t, dir)
}

// skipUnlessCanDenyDirReads skips a test that relies on chmod 0o000
// actually blocking a directory read: Windows ignores the Unix mode
// bits, and root ignores them too, so the test's own precondition
// would be silently false rather than exercising the unreadable-dir
// path.
func skipUnlessCanDenyDirReads(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0o000 does not deny directory reads on windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores mode 0o000")
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func setupGitRepo(t *testing.T) string {
	t.Helper()
	isolateGit(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	return dir
}

// instructionsProject is a project in the working folder whose config
// enables claude and codex, with the file a link will lead to outside it.
func instructionsProject(t *testing.T) (root, secret string) {
	t.Helper()
	secret = outsideSecret(t)
	root = testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	return root, secret
}

func linkedSourceSkill(t *testing.T) (spec.Entry, string) {
	t.Helper()
	return importtest.LinkedSourceSkill(t, skillSpec("demo", ""))
}

const linkedMarker = "TOPSECRET-TOKEN=abc123"

const handWrittenCursorMCP = `{"mcpServers": {"linear": {"url": "https://mcp.linear.app/sse"}}}` + "\n"

func silence(t *testing.T) {
	t.Helper()
	testutil.SilenceStreams(t)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// isolateGit points git at an empty user config, so a developer's
// core.hooksPath or commit signing cannot leak into a test. It returns
// the user config path.
func isolateGit(t *testing.T) string {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tname = test\n\temail = test@example.com\n[commit]\n\tgpgsign = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return cfg
}

func outsideSecret(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows, and Git may check one out as a plain file")
	}
	secret := filepath.Join(t.TempDir(), "creds")
	writeFile(t, secret, linkedMarker+"\n")
	return secret
}

func skillSpec(name, extra string) string {
	return "---\nname: " + name + "\ndescription: Work one issue.\n" + extra + "---\nSteps.\n"
}
