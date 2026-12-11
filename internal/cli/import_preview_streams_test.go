package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A preview holds what its importers print in its own run, not in the
// process streams, so a line another goroutine prints meanwhile goes
// where that goroutine sent it and never into the preview's output. The
// line starts with the arrow a preview leaves out of what it held, so a
// hold that takes it drops it.
func TestImportPreview_HoldsItsOutputOffTheProcessStreams(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "## sliced\n\nbody\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	var log, diagnostics bytes.Buffer
	output := runOutput{Out: &log, Err: &diagnostics, Warn: &diagnostics, Notes: adapters.NewNotes(&diagnostics)}
	const other = "\u2192 printed by another goroutine"

	printed := 0
	stdout := captureStdout(t, func() {
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = fmt.Fprintln(os.Stdout, other)
				printed++
			}
		}()
		err := dryRunImport([]string{"claude"}, nil, false, requirementOptions{}, output)
		close(stop)
		<-done
		if err != nil {
			t.Errorf("dry-run: %v", err)
		}
	})

	if held := log.String() + diagnostics.String(); strings.Contains(held, other) {
		t.Errorf("the preview's output holds another goroutine's line:\n%s", held)
	}
	if !strings.Contains(stdout, "would write ") {
		t.Errorf("standard output lacks the plan:\n%s", stdout)
	}
	if got := strings.Count(stdout, other+"\n"); got != printed {
		t.Errorf("standard output got %d of the %d lines another goroutine printed", got, printed)
	}
}

func TestUseDryRun_HiddenSyncLeavesUnrelatedStdoutAlone(t *testing.T) {
	testutil.TempCwd(t)
	t.Setenv(envUserRoot, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\nbuiltins: []\ngitignore: {enabled: false}\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "---\nname: style\n---\nUse tabs.\n")

	const other = "stdout from another goroutine"
	var syncOutput bytes.Buffer
	stdout := captureStdout(t, func() {
		emitting, finished, printed := make(chan struct{}), make(chan struct{}), make(chan struct{})
		var printErr error
		go func() {
			defer close(printed)
			select {
			case <-emitting:
				_, printErr = fmt.Fprintln(os.Stdout, other)
			case <-finished:
			}
		}()
		emit := emitAdapter
		var once sync.Once
		emitAdapter = func(sess *adapters.Session, adapter adapters.Adapter, bundle spec.Bundle, cfg *config.Config, dryRun bool) error {
			once.Do(func() {
				close(emitting)
				<-printed
			})
			return emit(sess, adapter, bundle, cfg, dryRun)
		}
		defer func() { emitAdapter = emit }()
		_, err := trySyncInCopy(runOutput{Out: &syncOutput, Err: &syncOutput}, nil, projectfs.Access{}, nil)
		close(finished)
		<-printed
		if err != nil {
			t.Errorf("hidden sync: %v", err)
		}
		if printErr != nil {
			t.Errorf("unrelated stdout write: %v", printErr)
		}
	})
	if stdout != other+"\n" {
		t.Errorf("process stdout = %q, want %q", stdout, other+"\n")
	}
	if syncOutput.Len() != 0 {
		t.Errorf("hidden sync output = %q, want empty", syncOutput.String())
	}
}
