package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// --jobs says the output is identical regardless, yet each target's
// goroutine printed its dry-run files as it went, so they interleaved.
func TestSync_DryRunPrintsTheSameOrderEveryRun(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\n")
	for i := range 6 {
		writeFile(t, fmt.Sprintf(".agnostic-ai/agents/helper%d.md", i), fmt.Sprintf("---\nname: helper%d\ndescription: Helps\n---\nHelp.\n", i))
		writeFile(t, fmt.Sprintf(".agnostic-ai/skills/review%d/SKILL.md", i), fmt.Sprintf("---\nname: review%d\ndescription: Reviews\n---\nReview.\n", i))
	}
	if out, err := runCLI(t, "sync", "-q"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	dryRun := func(jobs string) string {
		var out string
		out = captureStdout(t, func() {
			if o, err := runCLI(t, "sync", "--dry-run", "--jobs", jobs); err != nil {
				t.Errorf("sync --dry-run: %v\n%s", err, o)
			}
		})
		var heads []string
		for line := range strings.SplitSeq(out, "\n") {
			if strings.HasPrefix(line, "--- ") {
				heads = append(heads, line)
			}
		}
		return strings.Join(heads, "\n")
	}
	serial := dryRun("1")
	if serial == "" {
		t.Fatal("the dry run printed no file")
	}
	for i := range 10 {
		if got := dryRun("0"); got != serial {
			t.Fatalf("run %d with --jobs 0 differs from --jobs 1:\n%s\n\nwant:\n%s", i, got, serial)
		}
	}
}
