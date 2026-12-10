package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// keepWarner sets the warning writer to w for the test and puts the
// previous one back afterwards.
func keepWarner(t *testing.T, w io.Writer) {
	t.Helper()
	prev := adapters.Warner()
	adapters.SetWarner(w)
	t.Cleanup(func() { adapters.SetWarner(prev) })
}

func TestQuietOutput_LeavesTheCallingWriter(t *testing.T) {
	var buf bytes.Buffer
	out := runOutput{Verbosity: levelDefault, Err: &buf, Warn: &buf, Notes: adapters.NewNotes(&buf)}
	quietOutput(out).Notes.Warnf("quiet warning\n")
	out.Notes.Warnf("normal warning\n")
	if got := buf.String(); got != "normal warning\n" {
		t.Errorf("calling writer = %q, want only the normal warning", got)
	}
}

func TestInstalledState_RestoresTheEarlierWarner(t *testing.T) {
	silence(t)
	testutil.Chdir(t, demoProject(t))
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	keepWarner(t, &buf)

	if _, err := installedState("claude", cfg, b, "."); err != nil {
		t.Fatal(err)
	}

	if got := adapters.Warner(); got != io.Writer(&buf) {
		t.Fatalf("warner after installedState = %T, want the earlier buffer", got)
	}
}

// serve answers installed-state requests while other requests render,
// and a render writes its warnings to the warner installedState swaps.
// Run with -race.
func TestInstalledState_BesideARenderIsRaceFree(t *testing.T) {
	silence(t)
	testutil.Chdir(t, demoProject(t))
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	keepWarner(t, io.Discard)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 3 {
			if _, err := installedState("claude", cfg, b, "."); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			_, _ = fmt.Fprint(adapters.Warner(), "warning from a render\n")
		}
	}()
	wg.Wait()
}

func TestQuietFlag_KeepsTheCommandQuietAfterAPreview(t *testing.T) {
	var normal, preview bytes.Buffer
	root := NewRootCmd("test")
	root.SetErr(&normal)
	root.AddCommand(&cobra.Command{
		Use: "probe",
		Run: func(cmd *cobra.Command, _ []string) {
			adapters.NewNotes(&preview).Warnf("preview warning\n")
			outputFor(cmd).Notes.Warnf("quiet warning\n")
		},
	})
	if _, err := Execute(t.Context(), root, []string{"probe", "-q"}); err != nil {
		t.Fatal(err)
	}
	if normal.Len() != 0 || preview.String() != "preview warning\n" {
		t.Errorf("warning went to the wrong writer. Default %q, preview %q", &normal, &preview)
	}
}

// An import holds its output in a temp file by pointing os.Stderr at
// it. A helper that silences warnings inside it must not hand that file
// back as the warning writer, since the import closes it and the sync
// that follows would lose every warning. It runs in a fresh process, so
// the first lookup of the writer happens inside the held import.
func TestWithHeldOutput_WarningsReachStderrAfterward(t *testing.T) {
	const marker = "held-import-marker-warning"
	if os.Getenv("AGNOSTIC_AI_TEST_HELD_WARNER") == "1" {
		err := withHeldOutput(defaultOutput(), os.Stdout, os.Stderr, func(out heldImportOutput) (bool, error) {
			quietOutput(out.output).Notes.Warnf("quiet warning\n")
			return false, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintln(adapters.Warner(), marker)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWithHeldOutput_WarningsReachStderrAfterward$")
	cmd.Env = append(os.Environ(), "AGNOSTIC_AI_TEST_HELD_WARNER=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("child: %v\n%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), marker) {
		t.Errorf("a warning after a held import did not reach stderr; child stderr:\n%s", stderr.String())
	}
}

// probeWarningRoot is a fresh root with a probe command that writes
// marker as a warning.
func probeWarningRoot(marker string, stderr io.Writer) *cobra.Command {
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	root.SetErr(stderr)
	root.AddCommand(&cobra.Command{
		Use: "probe",
		Run: func(cmd *cobra.Command, _ []string) {
			outputFor(cmd).Notes.Warnf("%s\n", marker)
		},
	})
	root.SetArgs([]string{"probe"})
	return root
}

func TestQuietFlag_ALaterRunUsesItsOwnWriter(t *testing.T) {
	const marker = "later-run-marker-warning"
	dir := testutil.TempCwd(t)
	t.Setenv(envUserRoot, t.TempDir())
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\n---\nDeploy.\n")
	silence(t)
	var buf bytes.Buffer

	for _, args := range [][]string{{"explain", "deploy", "-q"}, {"compare", "claude", "cline", "-q"}} {
		if _, stderr, err := runSplit(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
		if err := probeWarningRoot(marker, &buf).Execute(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), marker) {
			t.Errorf("a run without -q after %v lost its warning: %q", args, &buf)
		}
		buf.Reset()
	}
}

// A run without -q keeps an io.Discard a caller set on purpose, as a
// test that silences parallel emission does.
func TestQuietFlag_ARunWithoutItKeepsACallersDiscard(t *testing.T) {
	silence(t)
	got := captureStderr(t, func() {
		if err := probeWarningRoot("probe warning", io.Discard).Execute(); err != nil {
			t.Fatal(err)
		}
	})
	if got != "" {
		t.Errorf("explicit discard wrote to stderr: %q", got)
	}
}

func TestRunInProcess_KeepsTheCallingCommandQuiet(t *testing.T) {
	dir := testutil.TempCwd(t)
	t.Setenv(envUserRoot, t.TempDir())
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	var normal bytes.Buffer
	root := NewRootCmd("test")
	root.SetErr(&normal)
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(cmd *cobra.Command, _ []string) error {
			h := &settingsHandler{version: "test"}
			for range 2 {
				if body, err := h.runInProcess(context.Background(), "validate"); err != nil {
					t.Errorf("validate: %v\n%s", err, body)
					return err
				}
				outputFor(cmd).Notes.Warnf("quiet warning\n")
			}
			return nil
		},
	})
	if _, err := Execute(t.Context(), root, []string{"probe", "-q"}); err != nil {
		t.Fatal(err)
	}
	if normal.Len() != 0 {
		t.Errorf("nested runs wrote warnings to the quiet caller, output %q", &normal)
	}
}

func TestQuietFlag_ANestedRunKeepsItsDestination(t *testing.T) {
	var normal, nested bytes.Buffer
	root := NewRootCmd("test")
	root.SetErr(&normal)
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(cmd *cobra.Command, _ []string) error {
			child := probeWarningRoot("nested warning", &nested)
			if _, err := Execute(t.Context(), child, []string{"probe"}); err != nil {
				return err
			}
			outputFor(cmd).Notes.Warnf("quiet warning\n")
			return nil
		},
	})
	if _, err := Execute(t.Context(), root, []string{"probe", "-q"}); err != nil {
		t.Fatal(err)
	}
	if err := probeWarningRoot("next warning", &normal).Execute(); err != nil {
		t.Fatal(err)
	}
	if normal.String() != "next warning\n" || nested.String() != "nested warning\n" {
		t.Errorf("warning went to the wrong writer. Default %q, nested %q", &normal, &nested)
	}
}
