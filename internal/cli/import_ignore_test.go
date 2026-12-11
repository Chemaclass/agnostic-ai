package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Import followed by sync must preserve ordered negations and pattern
// whitespace on every target sharing the ignore-file writer (#761).
func TestImportIgnore_PreservesHandAuthoredPatternsOnEveryTarget(t *testing.T) {
	ignoreFiles := map[string]string{
		"aider":    ".aiderignore",
		"augment":  ".augmentignore",
		"crush":    ".crushignore",
		"cursor":   ".cursorignore",
		"gemini":   ".geminiignore",
		"qwen":     ".qwenignore",
		"junie":    ".aiignore",
		"kiro":     ".kiroignore",
		"kilo":     ".kilocodeignore",
		"trae":     ".trae/.ignore",
		"windsurf": ".devinignore",
	}
	for target := range adapters.TargetsSupportingKind()[spec.KindIgnore] {
		t.Run(target, func(t *testing.T) {
			file, ok := ignoreFiles[target]
			if !ok {
				t.Fatalf("no native ignore fixture for %s", target)
			}
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)

			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
			const handAuthored = " leading.key\n# hand-authored by the team\nmy-secrets/\n!example.key\n*.key\ntrailing.key\\ \n"
			path := filepath.Join(dir, filepath.FromSlash(file))
			writeFile(t, path, handAuthored)

			execCLI(t, "import", target)

			spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", target+".md"))
			for _, want := range []string{"name: " + target, "target: " + target, file, "my-secrets/", "*.key"} {
				if !strings.Contains(spec, want) {
					t.Errorf("imported ignore spec missing %q:\n%s", want, spec)
				}
			}
			if !strings.Contains(spec, "\n\n```gitignore\n"+handAuthored+"```\n") {
				t.Errorf("import changed pattern order or whitespace: %q", spec)
			}

			execCLI(t, "sync", "-t", target)
			if got := readFile(t, path); !strings.HasSuffix(got, handAuthored) {
				t.Errorf("sync changed imported patterns: %q", got)
			}
		})
	}
}

// An ignore file describes one tool's indexing, so the imported spec
// targets that tool. Unscoped, it reached every target and a
// multi-target sync reported it as unsupported by the rest (#1274).
func TestImportIgnore_TargetsTheToolItCameFrom(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	warnings := new(bytes.Buffer)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor]\n")
	const handAuthored = "/res/*\n"
	path := filepath.Join(dir, ".cursorignore")
	writeFile(t, path, handAuthored)

	if out, err := runCLIWithStderr(t, warnings, "import", "cursor"); err != nil {
		t.Fatalf("command: %v\n%s", err, out)
	}
	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "cursor.md"))
	if !strings.Contains(spec, "\ntarget: cursor\n") {
		t.Errorf("imported ignore spec does not target cursor:\n%s", spec)
	}

	if out, err := runCLIWithStderr(t, warnings, "sync"); err != nil {
		t.Fatalf("command: %v\n%s", err, out)
	}
	if strings.Contains(warnings.String(), "unsupported") {
		t.Errorf("sync reported the imported ignore spec as unsupported: %q", warnings.String())
	}
	if got := readFile(t, path); !strings.HasSuffix(got, "\n"+handAuthored) {
		t.Errorf("sync changed imported patterns: %q", got)
	}
}

// Markdown formatters rewrite `*` and `_` in plain text, so an imported
// spec keeps its patterns in a fenced block they leave alone (#1275).
func TestImportIgnore_WritesPatternsInAFencedBlock(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor]\n")
	const handAuthored = "/res/*\n!/res/keep/**\n"
	path := filepath.Join(dir, ".cursorignore")
	writeFile(t, path, handAuthored)

	execCLI(t, "import", "cursor")

	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "cursor.md"))
	if !strings.HasSuffix(spec, "\n\n```gitignore\n"+handAuthored+"```\n") {
		t.Errorf("imported patterns not in a fenced block:\n%s", spec)
	}

	execCLI(t, "sync", "-t", "cursor")
	if got := readFile(t, path); !strings.HasSuffix(got, "\n"+handAuthored) || strings.Contains(got, "```") {
		t.Errorf("sync changed imported patterns: %q", got)
	}
}

// A pattern line that starts with backticks must not close the fence.
func TestImportIgnore_FenceOutrunsBacktickPatterns(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor]\n")
	const handAuthored = "```\n*.key\n"
	path := filepath.Join(dir, ".cursorignore")
	writeFile(t, path, handAuthored)

	execCLI(t, "import", "cursor")
	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "cursor.md"))
	if !strings.Contains(spec, "````gitignore\n"+handAuthored+"````\n") {
		t.Errorf("fence does not outrun the backtick pattern:\n%s", spec)
	}

	execCLI(t, "sync", "-t", "cursor")
	if got := readFile(t, path); !strings.HasSuffix(got, "\n"+handAuthored) {
		t.Errorf("sync changed imported patterns: %q", got)
	}
}

func TestImportIgnore_NormalizesBOMAndWindowsLineEndings(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor]\n")
	path := filepath.Join(dir, ".cursorignore")
	writeFile(t, path, "\uFEFF leading.key\r\n!example.key\r\n*.key\r\ntrailing.key\\ \r\n")

	execCLI(t, "import", "cursor")
	execCLI(t, "sync", "-t", "cursor")

	got := readFile(t, path)
	const patterns = " leading.key\n!example.key\n*.key\ntrailing.key\\ \n"
	if !strings.HasSuffix(got, patterns) || strings.Contains(got, "\uFEFF") {
		t.Errorf("BOM or line ending normalization changed patterns: %q", got)
	}
}

// Devin reads `.devinignore` and the legacy `.windsurfignore`, and sync
// writes both. A project that hand-authored
// only the second one must still have its patterns read back before
// sync takes the file over (#863).
func TestImportIgnore_WindsurfFallsBackToWindsurfignore(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [windsurf]\n")
	const handAuthored = "# hand-authored by the team\nmy-secrets/\n*.key\n"
	writeFile(t, filepath.Join(dir, ".windsurfignore"), handAuthored)

	execCLI(t, "import", "windsurf")

	spec := readFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "windsurf.md"))
	for _, want := range []string{".windsurfignore", "my-secrets/", "*.key"} {
		if !strings.Contains(spec, want) {
			t.Errorf("imported ignore spec missing %q:\n%s", want, spec)
		}
	}

	execCLI(t, "sync", "-t", "windsurf")
	for _, name := range []string{".windsurfignore", ".devinignore"} {
		if got := readFile(t, filepath.Join(dir, name)); !strings.HasSuffix(got, handAuthored) {
			t.Errorf("sync changed imported patterns in %s: %q", name, got)
		}
	}
}

// A file agnostic-ai generated is not user content: the specs behind it
// are already the source of truth. Re-importing it would emit every
// pattern twice on the next sync.
func TestImportIgnore_SkipsItsOwnGeneratedFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "secrets.md"),
		"---\nname: secrets\n---\n\nmy-secrets/\n")
	execCLI(t, "sync", "-t", "kiro")
	execCLI(t, "import", "kiro")

	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "ignore", "kiro.md")); !os.IsNotExist(err) {
		t.Errorf("a generated .kiroignore must not import back into a spec: %v", err)
	}
}

// The import summary counts ignores. Its absence is what made the
// silent overwrite invisible: `import kiro` reported four kinds and
// never mentioned the file it could not read.
func TestImportIgnore_SummaryCountsIgnores(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".kiroignore"), "my-secrets/\n")

	var buf bytes.Buffer
	prev := logOut
	logOut = &buf
	defer func() { logOut = prev }()

	execCLI(t, "import", "kiro")

	if !strings.Contains(buf.String(), "1 ignore file") {
		t.Errorf("import summary should count ignores, got %q", buf.String())
	}
}

// TestImportIgnore_RescuesAFileSyncRefusesToOverwrite is the end-to-end
// shape of #754: a hand-authored ignore file plus an ignore spec. sync
// refuses rather than destroying the patterns, `import` copies them
// into a spec, and the next sync writes a file holding both sets.
func TestImportIgnore_RescuesAFileSyncRefusesToOverwrite(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [kiro]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "build.md"),
		"---\nname: build\n---\n\ndist/\nnode_modules/\n")
	const handAuthored = "# hand-authored by the team\nmy-secrets/\n*.key\n"
	writeFile(t, filepath.Join(dir, ".kiroignore"), handAuthored)

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "kiro"})
	if err := root.Execute(); err == nil {
		t.Fatal("sync must refuse to overwrite a hand-authored ignore file")
	}
	if got := readFile(t, filepath.Join(dir, ".kiroignore")); got != handAuthored {
		t.Fatalf("sync must leave the hand-authored file untouched, got:\n%s", got)
	}

	execCLI(t, "import", "kiro")
	execCLI(t, "sync", "-t", "kiro")

	got := readFile(t, filepath.Join(dir, ".kiroignore"))
	for _, want := range []string{"my-secrets/", "*.key", "dist/", "node_modules/"} {
		if !strings.Contains(got, want) {
			t.Errorf("rescued .kiroignore lost %q:\n%s", want, got)
		}
	}
}
