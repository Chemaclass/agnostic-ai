package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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

// --quiet sets the warner to io.Discard; a helper that silences
// warnings for its own render must not turn them back on for the rest
// of the command.
func TestQuietFlag_StaysQuietAfterAHelperSilencedWarnings(t *testing.T) {
	dir := testutil.TempCwd(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cline]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "deploy.md"), "---\nname: deploy\nargument-hint: '[version]'\n---\nDeploy.\n")
	silence(t)
	keepWarner(t, &bytes.Buffer{})

	for _, args := range [][]string{
		{"explain", "deploy", "-q"},
		{"graph", "-q"},
		{"compare", "claude", "cline", "-q"},
	} {
		if _, stderr, err := runSplit(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr)
		}
		if got := adapters.Warner(); got != io.Discard {
			t.Errorf("%v: warner after the command = %T, want io.Discard so later warnings stay quiet", args, got)
		}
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
