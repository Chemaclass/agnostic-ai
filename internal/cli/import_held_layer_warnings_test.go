package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// captureStreams points both process streams at one pipe while fn runs,
// as a shell does with 2>&1, and returns what fn wrote to them in order.
func captureStreams(t *testing.T, fn func()) string {
	t.Helper()
	stdout, stderr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = w, w
	defer func() { os.Stdout, os.Stderr = stdout, stderr }()
	done := make(chan struct{})
	var buf bytes.Buffer
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()
	fn()
	_ = w.Close()
	<-done
	return buf.String()
}

// A warning the layers of the project print while an import runs is
// part of the import's held output: a refused import drops it, and a
// kept one prints it after the lines it held.
func TestImport_HoldsTheWarningsOfTheProjectLayers(t *testing.T) {
	for _, tc := range []struct {
		name, warning string
		seed          func(t *testing.T, dir string)
	}{
		{
			name:    "local folder that does not stat",
			warning: "! stat " + filepath.Join(".agnostic-ai", "local"),
			seed: func(t *testing.T, dir string) {
				t.Helper()
				if err := os.Symlink("local", filepath.Join(dir, ".agnostic-ai", "local")); err != nil {
					t.Skipf("symlink: %v", err)
				}
			},
		},
		{
			name:    "packs lock that does not parse",
			warning: "! parse " + packsLockfile,
			seed: func(t *testing.T, dir string) {
				t.Helper()
				writeFile(t, filepath.Join(dir, packsLockfile), "{bad\n")
			},
		},
	} {
		project := func(t *testing.T) {
			t.Helper()
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
			writeFile(t, filepath.Join(dir, ".claude", "rules", "r.md"), "Rule from Claude.\n")
			writeFile(t, filepath.Join(dir, ".cursor", "rules", "c.mdc"), "---\ndescription: c\nalwaysApply: true\n---\nCursor rule.\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "Rule written by hand.\n")
			tc.seed(t, dir)
		}
		t.Run(tc.name+": refused import", func(t *testing.T) {
			project(t)
			var err error
			printed := captureStreams(t, func() { _, err = runCLI(t, "import", "claude") })
			if err == nil {
				t.Fatal("the import replaced a spec without --overwrite")
			}
			if printed != "" {
				t.Errorf("the refused import printed what it drops:\n%s", printed)
			}
		})
		t.Run(tc.name+": kept import", func(t *testing.T) {
			project(t)
			var err error
			printed := captureStreams(t, func() { _, err = runCLI(t, "import", "claude", "cursor", "--overwrite") })
			if err != nil {
				t.Fatalf("import: %v\n%s", err, printed)
			}
			held := strings.LastIndex(printed, "→ importing from cursor")
			warned := strings.Index(printed, tc.warning)
			if held < 0 || warned < held {
				t.Errorf("want %q after the held lines:\n%s", tc.warning, printed)
			}
		})
	}
}
