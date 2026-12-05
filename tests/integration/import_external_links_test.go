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
// outside the project, and returns what it printed.
func runImportRefused(t *testing.T, args ...string) string {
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
	return out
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
