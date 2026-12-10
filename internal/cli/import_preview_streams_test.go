package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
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
