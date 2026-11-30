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

// --quiet sets the warner to io.Discard; a helper inside the command
// that sends warnings elsewhere for its own render must put io.Discard
// back when it returns, not turn warnings on for the rest of the run.
func TestQuietFlag_AHelperInsideAQuietCommandRestoresDiscard(t *testing.T) {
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

	if during == io.Discard {
		t.Fatal("the helper did not swap the writer")
	}
	if after != io.Discard {
		t.Errorf("writer after the helper returned = %T, want io.Discard", after)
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

// A -q command leaves warnings silenced for the process, since helpers
// now restore the writer they found. A later command without -q on a
// fresh root, as serve and tests run them, must still deliver warnings
// to the startup writer. It runs in a fresh process, so that writer is
// the real stderr.
func TestQuietFlag_ALaterRunWithoutItGetsWarningsBack(t *testing.T) {
	const marker = "later-run-marker-warning"
	if os.Getenv("AGNOSTIC_AI_TEST_LATER_WARNER") == "1" {
		dir := testutil.TempCwd(t)
		t.Setenv("HOME", filepath.Join(dir, "home"))
		writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cline]\n")
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\n---\nDeploy.\n")
		if _, stderr, err := runSplit(t, "explain", "deploy", "-q"); err != nil {
			t.Fatalf("explain -q: %v\n%s", err, stderr)
		}
		root := NewRootCmd("test")
		root.AddCommand(&cobra.Command{
			Use: "probe",
			RunE: func(*cobra.Command, []string) error {
				_, _ = fmt.Fprintln(adapters.Warner(), marker)
				return nil
			},
		})
		root.SetArgs([]string{"probe"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestQuietFlag_ALaterRunWithoutItGetsWarningsBack$")
	cmd.Env = append(os.Environ(), "AGNOSTIC_AI_TEST_LATER_WARNER=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("child: %v\n%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), marker) {
		t.Errorf("a run without -q after a quiet one lost its warning; child stderr:\n%s", stderr.String())
	}
}

// A run without -q leaves a writer that is not io.Discard alone, such as
// a buffer a test set.
func TestQuietFlag_ARunWithoutItKeepsAWriterSetOnPurpose(t *testing.T) {
	silence(t)
	var buf bytes.Buffer
	keepWarner(t, &buf)
	root := NewRootCmd("test")
	root.AddCommand(&cobra.Command{Use: "probe", RunE: func(*cobra.Command, []string) error { return nil }})
	root.SetArgs([]string{"probe"})

	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	if got := adapters.Warner(); got != io.Writer(&buf) {
		t.Errorf("writer after a run without -q = %T, want the buffer set before", got)
	}
}

// A sync serve runs in process without -q gets warnings back for its own
// run, and a quiet server stays quiet after it.
func TestRunInProcess_KeepsAQuietServerQuiet(t *testing.T) {
	silence(t)
	dir := testutil.TempCwd(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	keepWarner(t, io.Discard)
	h := &settingsHandler{version: "test"}

	if out, err := h.runInProcess(context.Background(), "validate"); err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}

	if got := adapters.Warner(); got != io.Discard {
		t.Errorf("writer after an in-process run = %T, want the quiet server's io.Discard", got)
	}
}
