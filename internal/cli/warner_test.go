package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

// probeRoot is the root command with a probe subcommand that silences
// warnings for a render of its own, as the helpers do, then writes a
// warning. seen records the writer the warning went to.
func probeRoot(t *testing.T, seen *io.Writer, fail bool) *cobra.Command {
	t.Helper()
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	root := NewRootCmd("test")
	root.AddCommand(&cobra.Command{
		Use: "probe",
		RunE: func(*cobra.Command, []string) error {
			swapWarner(io.Discard)()
			*seen = adapters.Warner()
			_, _ = fmt.Fprint(adapters.Warner(), "probe warning\n")
			if fail {
				return errors.New("probe failed")
			}
			return nil
		},
	})
	return root
}

// --quiet silences warnings for its own command only. A helper inside it
// must not turn them back on, and once the command ends, on success or
// on error, the writer from before is back.
func TestQuietFlag_SilencesWarningsForItsOwnCommandOnly(t *testing.T) {
	silence(t)
	for _, fail := range []bool{false, true} {
		var buf bytes.Buffer
		keepWarner(t, &buf)
		var seen io.Writer

		_, err := Execute(probeRoot(t, &seen, fail), []string{"probe", "-q"})

		if fail != (err != nil) {
			t.Fatalf("fail=%v: err = %v", fail, err)
		}
		if seen != io.Discard || buf.Len() > 0 {
			t.Errorf("fail=%v: a quiet command wrote a warning after a helper returned: writer %T, %q", fail, seen, buf.String())
		}
		if got := adapters.Warner(); got != io.Writer(&buf) {
			t.Errorf("fail=%v: writer after a quiet command = %T, want the one from before", fail, got)
		}
	}
}

// A command without --quiet that runs after a quiet one in the same
// process, as serve and the tests run them, prints its warnings, even
// when the quiet run did not go through Execute.
func TestQuietFlag_NextCommandWithoutItPrintsWarnings(t *testing.T) {
	silence(t)
	var buf bytes.Buffer
	keepWarner(t, &buf)
	var seen io.Writer
	quiet := probeRoot(t, &seen, false)
	quiet.SetArgs([]string{"probe", "-q"})
	if err := quiet.Execute(); err != nil {
		t.Fatal(err)
	}

	if _, err := Execute(probeRoot(t, &seen, false), []string{"probe"}); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(buf.String(), "probe warning") {
		t.Errorf("the command after a quiet one lost its warning; writer %T, got %q", seen, buf.String())
	}
}

// -q and -v set verbosity for their own command only, so code that runs
// after it in the same process sees the verbosity from before.
func TestQuietFlag_RestoresVerbosityAfterTheCommand(t *testing.T) {
	silence(t)
	var seen io.Writer
	for _, tc := range []struct {
		flag string
		fail bool
	}{{"-q", false}, {"-v", false}, {"-q", true}} {
		root := probeRoot(t, &seen, tc.fail)
		root.SetArgs([]string{"probe", tc.flag})
		verbosity = levelDefault

		_ = root.Execute()

		if verbosity != levelDefault {
			t.Errorf("%s (fail=%v): verbosity after the command = %d, want %d", tc.flag, tc.fail, verbosity, levelDefault)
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

// Cobra keeps parsed flags on a command. A root run again must not stay
// quiet, and -v after a quiet run must not clash with the old --quiet.
func TestQuietFlag_AReusedRootStartsEachRunWithoutTheLastFlags(t *testing.T) {
	silence(t)
	var buf bytes.Buffer
	keepWarner(t, &buf)
	var seen io.Writer
	root := probeRoot(t, &seen, false)

	if _, err := Execute(root, []string{"probe", "-q"}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > 0 {
		t.Fatalf("the quiet run printed a warning: %q", buf.String())
	}
	if _, err := Execute(root, []string{"probe"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "probe warning") {
		t.Errorf("the run after a quiet one on the same root lost its warning; writer %T", seen)
	}
	if _, err := Execute(root, []string{"probe", "-v"}); err != nil {
		t.Errorf("-v after a quiet run on the same root: %v", err)
	}
}

// view runs serve as a command of its own. When the first port is taken
// between the probe and the bind, that failed serve run must not end the
// quiet state of the view run around it: the retry prints only the
// address, and the writer from before is back once view ends.
func TestQuietFlag_ViewStaysQuietWhenTheFirstBindFails(t *testing.T) {
	silence(t)
	var buf bytes.Buffer
	keepWarner(t, &buf)
	prevVerbosity := verbosity
	t.Cleanup(func() { verbosity = prevVerbosity })
	verbosity = levelDefault
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	ports := append([]string{held.Addr().String()}, freeLoopbackAddrs(t, 1)...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	probes := 0
	view := newViewCmdWithPorts(func(string) error { cancel(); return nil }, func(addr string, _ time.Duration) *viewServer {
		if addr == ports[0] {
			if probes++; probes > 1 {
				return &viewServer{OK: true, Root: t.TempDir(), UI: true}
			}
		}
		return nil
	}, ports, time.Now)
	root := NewRootCmd("test")
	for _, c := range root.Commands() {
		if c.Name() == "view" {
			root.RemoveCommand(c)
		}
	}
	root.AddCommand(view)
	root.SetContext(ctx)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"view", "-q", "--dir", project})

	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	if want := "Serving agnostic-ai at http://" + ports[1] + "/\n"; out.String() != want {
		t.Errorf("view -q printed %q, want only %q", out.String(), want)
	}
	if got := adapters.Warner(); got != io.Writer(&buf) {
		t.Errorf("writer after view = %T, want the one from before", got)
	}
	if verbosity != levelDefault {
		t.Errorf("verbosity after view = %d, want %d", verbosity, levelDefault)
	}
}

// blockingRoot is the root command with a hold subcommand that reports
// the verbosity and warner it sees, then waits for release.
func blockingRoot(started chan<- runState, release <-chan struct{}) *cobra.Command {
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.AddCommand(&cobra.Command{
		Use: "hold",
		RunE: func(*cobra.Command, []string) error {
			started <- runState{verbosity: verbosity, warner: adapters.Warner()}
			<-release
			return nil
		},
	})
	return root
}

// serve runs syncs in process. A sync started under a quiet server keeps
// the silenced writer it began with and its own -v, even after the server
// run ends first, and once it ends too the state from before both is back.
func TestRunState_AnInnerRunOutlivingItsServerKeepsItsOwnState(t *testing.T) {
	silence(t)
	var buf bytes.Buffer
	keepWarner(t, &buf)
	prevVerbosity := verbosity
	t.Cleanup(func() { verbosity = prevVerbosity })
	verbosity = levelDefault

	innerStarted := make(chan runState, 1)
	releaseInner := make(chan struct{})
	innerDone := make(chan error, 1)
	outerStarted := make(chan runState, 1)
	server := NewRootCmd("test")
	server.SetOut(io.Discard)
	server.SetErr(io.Discard)
	server.AddCommand(&cobra.Command{
		Use: "serve-probe",
		RunE: func(*cobra.Command, []string) error {
			outerStarted <- runState{verbosity: verbosity, warner: adapters.Warner()}
			inner := blockingRoot(innerStarted, releaseInner)
			go func() { innerDone <- executeDirect(inner, "hold", "-v") }()
			if got := <-innerStarted; got.verbosity != 1 || got.warner != io.Discard {
				t.Errorf("sync run state = verbosity %d, writer %T, want its own -v and the quiet server writer", got.verbosity, got.warner)
			}
			return nil
		},
	})

	if err := executeDirect(server, "serve-probe", "-q"); err != nil {
		t.Fatal(err)
	}
	if got := <-outerStarted; got.verbosity != levelQuiet || got.warner != io.Discard {
		t.Fatalf("server run state = %+v, want quiet", got)
	}
	if verbosity != 1 || adapters.Warner() != io.Discard {
		t.Errorf("after the server ended, the sync still running sees verbosity %d and writer %T, want its own -v and the writer it began with", verbosity, adapters.Warner())
	}
	close(releaseInner)
	if err := <-innerDone; err != nil {
		t.Fatal(err)
	}
	if verbosity != levelDefault || adapters.Warner() != io.Writer(&buf) {
		t.Errorf("after both ended: verbosity %d, writer %T, want the state from before", verbosity, adapters.Warner())
	}
}

// Runs that begin and end at the same time, in any order, keep the run
// state consistent; run with -race. The server ends while its in-process
// syncs may still be running, so the frames are shared across goroutines.
func TestRunState_ConcurrentBeginAndEndAreRaceFree(t *testing.T) {
	var buf bytes.Buffer
	keepWarner(t, &buf)
	prevVerbosity := verbosity
	t.Cleanup(func() { verbosity = prevVerbosity })

	frames := make(chan *runState, 16)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() { frames <- beginRun(i%2 == 0, 1) })
	}
	wg.Wait()
	close(frames)
	for frame := range frames {
		wg.Go(func() { endRun(frame) })
	}
	wg.Wait()
	if adapters.Warner() != io.Writer(&buf) {
		t.Errorf("writer after all runs = %T, want the one from before", adapters.Warner())
	}
}

func executeDirect(root *cobra.Command, args ...string) error {
	root.SetArgs(args)
	return root.Execute()
}

// A root run again directly, without Execute, starts each run without
// the flags of the run before, while code after a run, such as
// OfferErrorRecovery, still reads the flags that run set.
func TestQuietFlag_ADirectlyReusedRootStartsEachRunWithoutTheLastFlags(t *testing.T) {
	silence(t)
	var buf bytes.Buffer
	keepWarner(t, &buf)
	var seen io.Writer
	root := probeRoot(t, &seen, false)

	if err := executeDirect(root, "probe", "-q"); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > 0 {
		t.Fatalf("the quiet run printed a warning: %q", buf.String())
	}
	if f := root.PersistentFlags().Lookup("quiet"); f.Value.String() != "true" {
		t.Errorf("after a -q run, --quiet reads %q; code after the run needs its value", f.Value.String())
	}
	if err := executeDirect(root, "probe"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "probe warning") {
		t.Errorf("the direct run after a quiet one on the same root lost its warning; writer %T", seen)
	}
	if err := executeDirect(root, "probe", "-v"); err != nil {
		t.Errorf("-v after a quiet run on the same root: %v", err)
	}
}
