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

func TestQuiet_RestoresTheEarlierWarner(t *testing.T) {
	var buf bytes.Buffer
	keepWarner(t, &buf)

	quiet()()

	if got := adapters.Warner(); got != io.Writer(&buf) {
		t.Fatalf("warner after quiet()() = %T, want the earlier buffer", got)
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

// --quiet silences warnings; a helper inside the command that sends
// warnings elsewhere for its own render must put the quiet writer back
// when it returns, not turn warnings on for the rest of the run.
func TestQuietFlag_AHelperInsideAQuietCommandRestoresTheQuietWriter(t *testing.T) {
	silence(t)
	keepWarner(t, &bytes.Buffer{})
	prevVerbosity := verbosity
	t.Cleanup(func() { verbosity = prevVerbosity })
	var during, after io.Writer
	root := NewRootCmd("test")
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(*cobra.Command, []string) error {
			restore := swapWarner(&bytes.Buffer{})
			during = adapters.Warner()
			restore()
			after = adapters.Warner()
			return nil
		},
	})
	root.SetArgs([]string{"probe", "-q"})

	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	if _, ok := during.(*quietWriter); ok {
		t.Fatal("the helper did not swap the writer")
	}
	if _, ok := after.(*quietWriter); !ok {
		t.Errorf("writer after the helper returned = %T, want the quiet writer", after)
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
		err := withHeldOutput(func() (bool, error) {
			swapWarner(io.Discard)()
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
func probeWarningRoot(marker string) *cobra.Command {
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(*cobra.Command, []string) error {
			_, _ = fmt.Fprintln(adapters.Warner(), marker)
			return nil
		},
	})
	root.SetArgs([]string{"probe"})
	return root
}

// A -q command leaves warnings silenced for the process, as serve and the
// tests run commands. A later run without -q on a fresh root gets back
// the writer that was there before the quiet one.
func TestQuietFlag_ALaterRunWithoutItGetsTheEarlierWriterBack(t *testing.T) {
	const marker = "later-run-marker-warning"
	dir := testutil.TempCwd(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\n---\nDeploy.\n")
	silence(t)
	prevVerbosity := verbosity
	t.Cleanup(func() { verbosity = prevVerbosity })
	var buf bytes.Buffer
	keepWarner(t, &buf)

	for _, args := range [][]string{{"explain", "deploy", "-q"}, {"compare", "claude", "cline", "-q"}} {
		if _, stderr, err := runSplit(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
		if err := probeWarningRoot(marker).Execute(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), marker) {
			t.Errorf("a run without -q after %v lost its warning; writer %T", args, adapters.Warner())
		}
		buf.Reset()
	}
}

// A run without -q keeps an io.Discard a caller set on purpose, as a
// test that silences parallel emission does.
func TestQuietFlag_ARunWithoutItKeepsACallersDiscard(t *testing.T) {
	silence(t)
	keepWarner(t, io.Discard)

	if err := probeWarningRoot("probe warning").Execute(); err != nil {
		t.Fatal(err)
	}

	if got := adapters.Warner(); got != io.Discard {
		t.Errorf("writer after a run without -q = %T, want the caller's io.Discard", got)
	}
}

// A sync serve runs in process without -q gets warnings back for its own
// run, and a quiet server stays quiet after it, for every such sync.
func TestRunInProcess_KeepsAQuietServerQuiet(t *testing.T) {
	silence(t)
	dir := testutil.TempCwd(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	keepWarner(t, &bytes.Buffer{})
	applyQuietWarner(true) // as the pre-run of serve -q does
	quiet := adapters.Warner()
	h := &settingsHandler{version: "test"}

	for range 2 {
		if out, err := h.runInProcess(context.Background(), "validate"); err != nil {
			t.Fatalf("validate: %v\n%s", err, out)
		}
		if got := adapters.Warner(); got != quiet {
			t.Errorf("writer after an in-process run = %T, want the quiet server's writer", got)
		}
	}
}

// A helper inside a quiet run swaps in its own buffer, and a second quiet
// run starts while that buffer is in place. Once the helper puts the
// first quiet writer back, a run without -q gets the writer from before
// the first quiet run, not the helper's buffer.
func TestQuietFlag_ANestedQuietRunKeepsEachDestination(t *testing.T) {
	silence(t)
	var before, helper bytes.Buffer
	keepWarner(t, &before)

	applyQuietWarner(true)
	restore := swapWarner(&helper)
	applyQuietWarner(true)
	restore()
	applyQuietWarner(false)
	_, _ = fmt.Fprint(adapters.Warner(), "next warning")

	if !strings.Contains(before.String(), "next warning") || helper.Len() > 0 {
		t.Errorf("the next warning went to %T: before %q, helper %q", adapters.Warner(), before.String(), helper.String())
	}
}
