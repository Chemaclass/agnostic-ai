package integration

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/cli"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const externalInstructions = "external-only instructions"

// projectWithExternalEntryFile creates a project holding toolDir and an
// entry file name that links to a file outside the project, and enters it.
func projectWithExternalEntryFile(t *testing.T, toolDir, name string) string {
	t.Helper()
	external := filepath.Join(t.TempDir(), name)
	must(t, os.WriteFile(external, []byte("# Shared\n\n"+externalInstructions+"\n"), 0o644))
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(dir, toolDir), 0o755))
	if err := os.Symlink(external, filepath.Join(dir, name)); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	testutil.Chdir(t, dir)
	return dir
}

// runImportRefused runs args, which must stop on the entry file linked
// outside the project.
func runImportRefused(t *testing.T, args ...string) {
	t.Helper()
	var err error
	out := captureStdout(t, func() {
		root := cli.NewRootCmd("test")
		root.SetArgs(args)
		err = root.Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "refusing to read") {
		t.Fatalf("%v = %v, want a link refusal", args, err)
	}
	if strings.Contains(out+err.Error(), externalInstructions) {
		t.Errorf("%v printed the linked text:\n%s\n%v", args, out, err)
	}
}

// An entry file linked outside the project stops import, as it stops
// sync, so no text from outside reaches the specs (#4566).
func TestImport_StopsOnAnEntryFileLinkedOutsideTheProject(t *testing.T) {
	cases := []struct {
		toolDir, name string
		args          []string
	}{
		{".claude", "CLAUDE.md", []string{"import", "all"}},
		{".gemini", "GEMINI.md", []string{"import", "all"}},
		{".claude", "CLAUDE.md", []string{"import", "claude"}},
		{".claude", "CLAUDE.md", []string{"import", "all", "--dry-run", "--diff"}},
		{".claude", "CLAUDE.md", []string{"import", "claude", "--dry-run", "--diff"}},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args, " ")+"/"+c.name, func(t *testing.T) {
			dir := projectWithExternalEntryFile(t, c.toolDir, c.name)

			runImportRefused(t, c.args...)

			assertNoFileContains(t, filepath.Join(dir, ".agnostic-ai"), externalInstructions)
		})
	}
}

// A folder link leading outside the project, at a place no importer
// opens by name, is not followed by the search for nested config. The
// preview prints no file from behind it, and plans the files the import
// then writes (#4586).
func TestImport_PreviewPrintsNothingFromAFolderLinkedOutsideTheProject(t *testing.T) {
	for _, source := range []string{"codex", "claude", "gemini"} {
		t.Run(source, func(t *testing.T) {
			outside := t.TempDir()
			for _, name := range []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md"} {
				must(t, os.WriteFile(filepath.Join(outside, name), []byte("# Shared\n\n"+externalInstructions+"\n"), 0o644))
			}
			dir := t.TempDir()
			must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex, gemini]\n"), 0o644))
			must(t, os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Root notes\n"), 0o644))
			if err := os.Symlink(outside, filepath.Join(dir, "sub")); err != nil {
				t.Skipf("symlinks unsupported: %v", err)
			}
			testutil.Chdir(t, dir)
			run := func(args ...string) string {
				var err error
				out := captureStdout(t, func() {
					root := cli.NewRootCmd("test")
					root.SetArgs(args)
					err = root.Execute()
				})
				if err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
				return out
			}

			plan := run("import", source, "--dry-run", "--diff")
			if strings.Contains(plan, externalInstructions) || strings.Contains(plan, "rules/sub.md") {
				t.Errorf("the preview printed a file from behind the link:\n%s", plan)
			}
			run("import", source)
			assertNoFileContains(t, filepath.Join(dir, ".agnostic-ai"), externalInstructions)
			if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "rules", "sub.md")); err == nil {
				t.Error("the import read a file through the link")
			}
		})
	}
}

// captureStdout returns what fn writes to os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	must(t, err)
	orig := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = orig })
	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()
	fn()
	os.Stdout = orig
	_ = w.Close()
	return <-done
}

func TestPiImport_RefusesNestedOverrideOutsideProject(t *testing.T) {
	dir := projectWithExternalEntryFile(t, "pkg", "AGENTS.override.md")
	must(t, os.Rename(filepath.Join(dir, "AGENTS.override.md"), filepath.Join(dir, "pkg/AGENTS.override.md")))
	runImportRefused(t, "import", "pi", "--dry-run", "--diff")
	runImportRefused(t, "import", "pi")
}
