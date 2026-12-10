package cli

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestExecute_SyncReportsNotesAfterQuietGraph(t *testing.T) {
	setupCoverageAcceptProject(t, "")
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	var warnings bytes.Buffer
	root.SetErr(&warnings)
	if _, err := Execute(t.Context(), root, []string{"graph", "-q"}); err != nil {
		t.Fatal(err)
	}
	if warnings.Len() != 0 {
		t.Errorf("quiet graph reported diagnostics: %s", &warnings)
	}
	if _, err := Execute(t.Context(), root, []string{"sync", "--all", "--gitignore=off", "--jobs=1"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnings.String(), codexToolsNote) {
		t.Errorf("sync should report its coverage note after a quiet command, got %q", &warnings)
	}
}

type serveStartup struct {
	ready chan<- struct{}
	bytes.Buffer
}

func (w *serveStartup) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	if strings.HasPrefix(string(p), "Serving agnostic-ai at ") {
		close(w.ready)
	}
	return n, err
}

func TestExecute_QuietServeAndVerboseSyncKeepTheirOutput(t *testing.T) {
	setupCoverageAcceptProject(t, "")
	t.Setenv(envUserRoot, t.TempDir())
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	serverCtx, stopServer := context.WithCancel(ctx)
	defer stopServer()
	server := NewRootCmd("test")
	serverReady := make(chan struct{})
	serverDone := make(chan error, 1)
	serverOut := &serveStartup{ready: serverReady}
	server.SetOut(serverOut)
	server.SetErr(io.Discard)
	go func() {
		_, err := Execute(serverCtx, server, []string{"serve", "-q", "--api-only", "--addr=127.0.0.1:0"})
		serverDone <- err
	}()
	select {
	case <-serverReady:
	case err := <-serverDone:
		t.Fatalf("server stopped before start: %v", err)
	case <-ctx.Done():
		t.Fatal("server did not start")
	}

	var syncOut, syncErr bytes.Buffer
	syncRoot := NewRootCmd("test")
	syncRoot.SetOut(&syncOut)
	syncRoot.SetErr(&syncErr)
	syncCmd, _, err := syncRoot.Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	proceed := make(chan struct{})
	syncCmd.PreRunE = func(_ *cobra.Command, _ []string) error {
		close(ready)
		select {
		case <-proceed:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	syncDone := make(chan error, 1)
	go func() {
		_, err := Execute(t.Context(), syncRoot, []string{"sync", "-v", "--all", "--gitignore=off", "--jobs=1"})
		syncDone <- err
	}()
	select {
	case <-ready:
	case err := <-syncDone:
		t.Fatalf("sync stopped before start: %v", err)
	case <-ctx.Done():
		t.Fatal("sync did not start")
	}
	stopServer()
	// The blocked sync can proceed as the server stops.
	close(proceed)
	if err := <-serverDone; err != nil {
		t.Errorf("serve stopped with %v", err)
	}
	if err := <-syncDone; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(serverOut.String(), "API-only mode;") {
		t.Errorf("quiet serve printed its API banner: %s", serverOut)
	}
	if !strings.Contains(syncOut.String(), "codex") || !strings.Contains(syncErr.String(), codexToolsNote) {
		t.Errorf("verbose sync lacked target and coverage details\nstdout: %s\nstderr: %s", &syncOut, &syncErr)
	}
}

func TestExecute_WarningsUseCommandStderr(t *testing.T) {
	previous := adapters.Warner()
	t.Cleanup(func() { adapters.SetWarner(previous) })
	adapters.SetWarner(io.Discard)

	run := func(stderr io.Writer) {
		root := NewRootCmd("test")
		if stderr != nil {
			root.SetErr(stderr)
		}
		root.AddCommand(&cobra.Command{
			Use: "emit-warning",
			Run: func(cmd *cobra.Command, _ []string) {
				outputFor(cmd).Notes.Warnf("test warning\n")
			},
		})
		if _, err := Execute(t.Context(), root, []string{"emit-warning"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := captureStderr(t, func() { run(nil) }); got != "test warning\n" {
		t.Errorf("default stderr = %q, want the warning", got)
	}
	var explicit bytes.Buffer
	run(&explicit)
	if got := explicit.String(); got != "test warning\n" {
		t.Errorf("explicit writer should receive the warning, got %q", got)
	}
}

func TestExecute_StatusReportsRequiresThroughItsOwnWriter(t *testing.T) {
	dir := testutil.TempCwd(t)
	t.Setenv(envUserRoot, t.TempDir())
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nrequires: \">=0.100.0\"\n")

	var stderr bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	root.SetErr(&stderr)
	if _, err := Execute(t.Context(), root, []string{"status"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "not a release build") {
		t.Errorf("status must report the unchecked requirement on its error writer, got %q", &stderr)
	}
	stderr.Reset()
	if _, err := Execute(t.Context(), root, []string{"status", "-q"}); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Errorf("quiet status emitted a diagnostic: %s", &stderr)
	}
}

func TestStatus_ReportsAdapterWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX shell")
	}
	testutil.TempCwd(t)
	t.Setenv(envUserRoot, t.TempDir())
	warningAdapterOnPath(t, "acme")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [acme]\n")

	_, warnings, err := runSplit(t, "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnings, "! acme: heads up") {
		t.Errorf("status omitted the adapter warning: %q", warnings)
	}

	_, warnings, err = runSplit(t, "status", "-q")
	if err != nil {
		t.Fatal(err)
	}
	if warnings != "" {
		t.Errorf("quiet status reported warnings: %q", warnings)
	}
}

func TestUseDryRun_ReportsAdapterWarnings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX shell")
	}
	useDryRunProject(t)
	warningAdapterOnPath(t, "acme")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [acme]\n")

	var legacy, later bytes.Buffer
	keepWarner(t, &legacy)
	var warnings string
	var err error
	captureStdout(t, func() {
		_, warnings, err = runSplit(t, "use", "gemini", "--dry-run")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(warnings, "! acme: heads up"); got != 2 {
		t.Errorf("use --dry-run reported %d adapter warnings, want two: %q", got, warnings)
	}
	if err := probeWarningRoot("later command warning", &later).Execute(); err != nil {
		t.Fatal(err)
	}
	if legacy.Len() != 0 || later.String() != "later command warning\n" {
		t.Errorf("preview affected warning destinations: shared %q, later command %q", &legacy, &later)
	}
}

func TestExecute_SyncReportsInvalidNativeAgentLimits(t *testing.T) {
	for _, tc := range []struct {
		target, field, portable string
	}{
		{"claude", "maxTurns", "4"},
		{"qwen", "maxTurns", "4"},
		{"cursor", "background", "true"},
		{"opencode", "maxTurns", "4"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			t.Setenv(envUserRoot, t.TempDir())
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+tc.target+"]\n")
			meta := "name: limits\ndescription: Test an agent limit.\n" + tc.field + ": " + tc.portable + "\nx-" + tc.target + ": {" + tc.field + ": invalid}\n"
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "limits.md"), "---\n"+meta+"---\nDo work.\n")

			root := NewRootCmd("test")
			root.SetOut(io.Discard)
			var stderr bytes.Buffer
			root.SetErr(&stderr)
			if _, err := Execute(t.Context(), root, []string{"sync", "--gitignore=off", "--jobs=1"}); err != nil {
				t.Fatal(err)
			}
			if want := "x-" + tc.target + "." + tc.field + " on agent limits"; !strings.Contains(stderr.String(), want) {
				t.Errorf("sync diagnostic lacks %q: %s", want, &stderr)
			}
		})
	}
}
