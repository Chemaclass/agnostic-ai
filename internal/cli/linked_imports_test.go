package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// inlineImportProject is a project that inlines `@path` lines for
// targets, with docs/x.md linked to a file outside it.
func inlineImportProject(t *testing.T, targets string) (root, secret string) {
	t.Helper()
	root, secret = instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: ["+targets+"]\nsync:\n  resolve-imports: inline\n")
	testutil.SymlinkOrSkip(t, secret, filepath.Join(root, "docs", "x.md"))
	return root, secret
}

func TestSync_StopsOnAnInlinedImportLinkedOutOfTheProject(t *testing.T) {
	for _, tc := range []struct{ file, targets string }{
		{adapters.AgnosticEntryPointPath, "claude, codex"},
		{adapters.ProjectLocalEntryPointPath, "claude, codex"},
		{adapters.AgnosticEntryPointPath, "junie"},
	} {
		t.Run(tc.file+"/"+tc.targets, func(t *testing.T) {
			root, secret := inlineImportProject(t, tc.targets)
			if tc.file != adapters.AgnosticEntryPointPath {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			writeFile(t, filepath.Join(root, filepath.FromSlash(tc.file)), "Notes.\n\n@docs/x.md\n")

			assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, "docs/x.md", secret)
		})
	}
}

func TestSync_InlinesAnImportAboveTheProject(t *testing.T) {
	root, _ := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	shared := t.TempDir()
	conventions := filepath.Join(shared, "CONVENTIONS.md")
	writeFile(t, conventions, "Shared conventions.\n")
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@"+relativeTo(t, filepath.Join(root, "x"), conventions)+"\n")

	// Outside every Git work tree the user's own config must allow the
	// folder first.
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	err := runSync(t, "--gitignore=off")
	if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
		t.Fatalf("want sync to stop on an import outside every repository, got %v", err)
	}
	testutil.AllowInUserConfig(t, shared)
	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with an import above the project: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "AGENTS.md")); err != nil || !strings.Contains(string(got), "Shared conventions.") {
		t.Errorf("AGENTS.md misses the imported text: %q, %v", got, err)
	}
}

func TestExplainInputs_SkipsAnInlinedImportLinkedOutOfTheProject(t *testing.T) {
	root, _ := inlineImportProject(t, "codex")
	writeFile(t, filepath.Join(root, "docs", "kept.md"), "Kept.\n")
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@docs/x.md\n@docs/kept.md\n")

	out, err := runCLI(t, "explain", "--inputs")
	if err != nil {
		t.Fatalf("explain --inputs: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if slices.Contains(lines, "docs/x.md") {
		t.Errorf("explain --inputs lists an import linked out of the project:\n%s", out)
	}
	if !slices.Contains(lines, "docs/kept.md") {
		t.Errorf("explain --inputs misses an import inside the project:\n%s", out)
	}
}

// ignoredImportProject is a Git project that inlines `@path` lines for
// codex, ignores .env, which holds the marker, and tracks docs/notes.md.
func ignoredImportProject(t *testing.T) string {
	t.Helper()
	root := testutil.TempCwd(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
	writeFile(t, filepath.Join(root, "docs", "notes.md"), "Tracked notes.\n")
	git(t, root, "add", ".gitignore", "docs/notes.md")
	return root
}

// assertOnlyEnvHoldsMarker fails when a file under root other than .env
// holds the marker.
func assertOnlyEnvHoldsMarker(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 || path == filepath.Join(root, ".env") {
			return err
		}
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), linkedMarker) {
			t.Errorf("%s holds the ignored text", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// An `@path` line naming a file Git ignores stops sync, whichever
// instructions file holds it, the personal one included, and no
// generated file receives the text.
func TestSync_StopsOnAnInlinedImportOfAFileGitIgnores(t *testing.T) {
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root := ignoredImportProject(t)
			writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			writeFile(t, filepath.Join(root, filepath.FromSlash(file)), "Notes.\n\n@.env\n")

			err := runSync(t, "--gitignore=off")

			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
				t.Fatalf("want a refusal, got %v", err)
			}
			for _, want := range []string{"AGENTS.md", ".env", "Git ignores"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not name %s: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), linkedMarker) {
				t.Errorf("the refusal leaks the ignored text: %v", err)
			}
			assertOnlyEnvHoldsMarker(t, root)
		})
	}
}

func TestExplainInputs_SkipsAnInlinedImportOfAFileGitIgnores(t *testing.T) {
	root := ignoredImportProject(t)
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@.env\n@docs/notes.md\n")

	out, err := runCLI(t, "explain", "--inputs")
	if err != nil {
		t.Fatalf("explain --inputs: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if slices.Contains(lines, ".env") {
		t.Errorf("explain --inputs lists an import of a file Git ignores:\n%s", out)
	}
	if !slices.Contains(lines, "docs/notes.md") {
		t.Errorf("explain --inputs misses a tracked import:\n%s", out)
	}
}

func TestSync_InlinesATrackedImportInAGitProject(t *testing.T) {
	root := ignoredImportProject(t)
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@docs/notes.md\n")

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with a tracked import: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "AGENTS.md")); err != nil || !strings.Contains(string(got), "Tracked notes.") {
		t.Errorf("AGENTS.md misses the imported text: %q, %v", got, err)
	}
}

// Outside a Git work tree no file is ignored, so the line inlines as
// before.
func TestSync_InlinesAnImportOfAnIgnoredNameWithoutGit(t *testing.T) {
	root, _ := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(root, ".env"), "Local notes.\n")
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "@.env\n")

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync without Git: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "AGENTS.md")); err != nil || !strings.Contains(string(got), "Local notes.") {
		t.Errorf("AGENTS.md misses the imported text: %q, %v", got, err)
	}
}

// gitFolderImportProject is a project in the sub folder of a repository,
// entered as the working folder, that inlines `@path` lines for codex.
// The repository's Git config and a sibling clone's hold the marker.
func gitFolderImportProject(t *testing.T) (root string) {
	t.Helper()
	outer := t.TempDir()
	root = filepath.Join(outer, "sub")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, root)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	writeFile(t, filepath.Join(outer, ".git", "config"), linkedMarker+"\n")
	writeFile(t, filepath.Join(outer, "other", ".git", "config"), linkedMarker+"\n")
	return root
}

// An `@path` line may leave the project by its spelling, yet sync stops
// on one that leads into a Git folder above the project, whose config
// can hold a token, and names the line's path.
func TestSync_StopsOnAnInlinedImportInAGitFolderAboveTheProject(t *testing.T) {
	for _, ref := range []string{"../.git/config", "../other/.git/config"} {
		t.Run(ref, func(t *testing.T) {
			root := gitFolderImportProject(t)
			writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Notes.\n\n@"+ref+"\n")

			err := runSync(t, "--gitignore=off")

			refusal, ok := errors.AsType[*projectfs.LinkRefusal](err)
			if !ok || refusal.Path != filepath.FromSlash(ref) || !strings.Contains(err.Error(), "Git folder") {
				t.Fatalf("want a refusal naming %s inside a Git folder, got %v", ref, err)
			}
			if strings.Contains(err.Error(), linkedMarker) {
				t.Errorf("the refusal leaks the Git config: %v", err)
			}
			assertNoMarker(t, root)
		})
	}
}

func TestLint_ReportsAnInlinedImportInAGitFolderAboveTheProject(t *testing.T) {
	root := gitFolderImportProject(t)
	writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Notes.\n\n@../.git/config\n")

	var out string
	var err error
	printed := captureStdout(t, func() { out, err = runCLI(t, "lint") })
	got := filepath.ToSlash(out + printed)
	if err == nil || strings.Contains(got, linkedMarker) || strings.Count(got, "Git folder") != 1 || !strings.Contains(got, "LINT053 [error] ../.git/config:") {
		t.Errorf("lint does not report the import from the Git folder once, or prints its text: %v\n%s", err, got)
	}
}
