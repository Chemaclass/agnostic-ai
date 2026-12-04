package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestRoot_VersionFlag(t *testing.T) {
	root := NewRootCmd("9.9.9")
	root.SetArgs([]string{"--version"})
	buf := &bytes.Buffer{}
	root.SetOut(buf)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte("9.9.9")) {
		t.Errorf("expected version 9.9.9 in output, got %s", buf.Bytes())
	}
}

func TestRoot_VerboseShortDoesNotPrintVersion(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("9.9.9")
	root.SetArgs([]string{"-v", "validate"})
	buf := &bytes.Buffer{}
	root.SetOut(buf)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf.Bytes(), []byte("9.9.9")) {
		t.Errorf("-v should be verbosity, not version; got %s", buf.Bytes())
	}
}

func TestRoot_QuietAndVerboseAreMutuallyExclusive(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"-q", "-v", "validate"})
	if err := root.Execute(); err == nil {
		t.Error("expected error when --quiet and --verbose combined")
	}
}

func TestRoot_QuietSuppressesSummary(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	prev := logOut
	buf := &bytes.Buffer{}
	logOut = buf
	t.Cleanup(func() { logOut = prev })

	root := NewRootCmd("test")
	root.SetArgs([]string{"-q", "sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Errorf("--quiet should suppress summary output, got %q", buf.String())
	}
}

func TestSync_Validate_List_OnFixture(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)

	// suppress noisy stderr/stdout from cobra during this test
	silence(t)

	for _, args := range [][]string{
		{"validate"},
		{"list"},
		{"sync", "-t", "claude"},
	} {
		root := NewRootCmd("test")
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, ".claude/rules/r1.md")); err != nil {
		t.Error("expected .claude/rules/r1.md after sync -t claude")
	}
}

func TestSync_DryRunDoesNotWrite(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude", "--dry-run"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude/rules/r1.md")); !os.IsNotExist(err) {
		t.Error("dry-run should not have produced claude rule file")
	}
}

func TestSync_UnknownConfigTargetIsSkipped(t *testing.T) {
	dir := setupFixture(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, no-such-target]\n")
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync"})
	if err := root.Execute(); err != nil {
		t.Errorf("an unresolved config target should not be a fatal error: %v", err)
	}
}

func setupFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"),
		[]byte("version: 1\n"), 0o644))
	must(os.MkdirAll(filepath.Join(dir, ".agnostic-ai", "rules"), 0o755))
	must(os.WriteFile(filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		[]byte("---\nname: r1\n---\nrule body"), 0o644))
	return dir
}

func silence(t *testing.T) {
	t.Helper()
	stdout, stderr := os.Stdout, os.Stderr
	warner := adapters.Warner()
	devnull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	os.Stdout = devnull
	os.Stderr = devnull
	t.Cleanup(func() {
		os.Stdout = stdout
		os.Stderr = stderr
		adapters.SetWarner(warner)
		_ = devnull.Close()
	})
	_ = io.Discard
}

func TestRoot_ResultsGoToStdout(t *testing.T) {
	testutil.Chdir(t, setupFixture(t))

	for _, args := range [][]string{{"list"}, {"status"}, {"validate"}} {
		var stdout string
		stderr := captureStderr(t, func() {
			stdout = captureStdout(t, func() {
				root := NewRootCmd("test")
				root.SetArgs(args)
				_ = root.Execute()
			})
		})
		if stdout == "" {
			t.Errorf("%v printed nothing to stdout; stderr: %q", args, stderr)
		}
	}
}
