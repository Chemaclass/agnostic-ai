//go:build windows

package cli

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Logs the time of a first sync of 500 specs with the real flush and
// without it. It asserts no bound: the numbers are read from the log.
func TestSync_FlushTimingOf500Specs(t *testing.T) {
	run := func(flush bool) time.Duration {
		testutil.Chdir(t, t.TempDir())
		silence(t)
		writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
		for i := range 500 {
			writeFile(t, fmt.Sprintf(".agnostic-ai/rules/r%d.md", i), fmt.Sprintf("---\nname: r%d\ndescription: Rule %d.\n---\nWrite short sentences.\n", i, i))
		}
		if !flush {
			outputs, name := flushOutputs, flushStateName
			flushOutputs = func([]string) error { return nil }
			flushStateName = func(string) error { return nil }
			defer func() { flushOutputs, flushStateName = outputs, name }()
		}
		start := time.Now()
		if err := runSync(t); err != nil {
			t.Fatalf("sync: %v", err)
		}
		return time.Since(start)
	}
	without := run(false)
	with := run(true)
	t.Errorf("FLUSHTIMING first sync of 500 specs: without flush %v, with flush %v", without, with)
	// A passing test prints nothing in CI, so the numbers go to the job summary.
	if summary := os.Getenv("GITHUB_STEP_SUMMARY"); summary != "" {
		if f, err := os.OpenFile(summary, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
			_, _ = fmt.Fprintf(f, "FLUSHTIMING first sync of 500 specs: without flush %v, with flush %v\n\n", without, with)
			_ = f.Close()
		}
	}
}
