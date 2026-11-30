package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
)

func TestExecute_SyncReportsNotesAfterQuietGraph(t *testing.T) {
	setupCoverageAcceptProject(t, "")
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	var warnings bytes.Buffer
	root.SetErr(&warnings)
	if _, err := Execute(root, []string{"graph", "-q"}); err != nil {
		t.Fatal(err)
	}
	if warnings.Len() != 0 {
		t.Errorf("quiet graph reported diagnostics: %s", &warnings)
	}
	if _, err := Execute(root, []string{"sync", "--all", "--gitignore=off", "--jobs=1"}); err != nil {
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
	server.SetContext(serverCtx)
	serverReady := make(chan struct{})
	serverDone := make(chan error, 1)
	serverOut := &serveStartup{ready: serverReady}
	server.SetOut(serverOut)
	server.SetErr(io.Discard)
	go func() {
		_, err := Execute(server, []string{"serve", "-q", "--api-only", "--addr=127.0.0.1:0"})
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
		_, err := Execute(syncRoot, []string{"sync", "-v", "--all", "--gitignore=off", "--jobs=1"})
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

func TestExecute_HonorsTheWarningDefaultAndExplicitWriter(t *testing.T) {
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
				outputFor(cmd).notes.Warnf("test warning\n")
			},
		})
		if _, err := Execute(root, []string{"emit-warning"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := captureStderr(t, func() { run(nil) }); got != "" {
		t.Errorf("default writer should discard the warning, got %q", got)
	}
	var explicit bytes.Buffer
	run(&explicit)
	if got := explicit.String(); got != "test warning\n" {
		t.Errorf("explicit writer should receive the warning, got %q", got)
	}
}
