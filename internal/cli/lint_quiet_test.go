package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// lintProject writes a claude project with one agent, and a second
// agent of the same name when duplicate is set, which lint fails on.
func lintProject(t *testing.T, duplicate bool) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "helper.md"), "---\nname: helper\ndescription: one\n---\nOne.\n")
	if duplicate {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "helper2.md"), "---\nname: helper\ndescription: two\n---\nTwo.\n")
	}
	testutil.Chdir(t, dir)
	// -q sets the package verbosity; put it back for the next test.
	withVerbosity(t, verbosity)
}

// lint -q printed "ok, 1 spec clean" on a clean project, although -q
// drops routine status (#4193).
func TestLint_QuietPrintsNothingOnACleanProject(t *testing.T) {
	lintProject(t, false)

	out, errOut, err := runSplit(t, "lint", "-q")
	if err != nil {
		t.Fatalf("lint -q on a clean project: %v", err)
	}
	if out != "" || errOut != "" {
		t.Errorf("lint -q on a clean project printed stdout %q, stderr %q", out, errOut)
	}
	file := filepath.Join(".agnostic-ai", "agents", "helper.md")
	out, errOut, err = runSplit(t, "lint", "-q", "--files", file)
	if err != nil || out != "" || errOut != "" {
		t.Errorf("lint -q --files on a clean file: err %v, stdout %q, stderr %q", err, out, errOut)
	}
}

// lint -q keeps the findings and their count and drops the explain hint.
func TestLint_QuietKeepsFindingsAndDropsTheHint(t *testing.T) {
	lintProject(t, true)

	out, _, err := runSplit(t, "lint", "-q")
	if err == nil {
		t.Errorf("lint -q passed with two agents named helper:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "LINT003 [error] ") || lines[1] != "" || lines[2] != "1 finding: 1 error, 0 warnings" || lines[3] != "" {
		t.Errorf("lint -q should print the finding, a blank line and the count, got:\n%s", out)
	}
}

// A failing run ended with a bare "lint failed", which said nothing the
// count above it had not (#4193).
func TestLint_FailureLineSaysWhatFailedTheRun(t *testing.T) {
	lintProject(t, true)

	out, _, err := runSplit(t, "lint")
	if err == nil {
		t.Fatalf("lint passed with two agents named helper:\n%s", out)
	}
	if got, want := err.Error(), "lint failed on 1 error"; got != want {
		t.Errorf("lint error = %q, want %q", got, want)
	}
	if !strings.HasSuffix(out, "\n1 finding: 1 error, 0 warnings\nRun `agnostic-ai explain LINT003` for a code's cause and fix.\n") {
		t.Errorf("a default run keeps the count and the explain hint, got:\n%s", out)
	}
}

// With --strict the line says that warnings failed the run.
func TestLint_StrictFailureLineNamesTheWarnings(t *testing.T) {
	lintProject(t, false)
	writeFile(t, filepath.Join(".agnostic-ai", "rules", "empty.md"), "---\nname: empty\n---\n")

	out, _, err := runSplit(t, "lint")
	if err != nil {
		t.Fatalf("a warning must not fail lint without --strict: %v\n%s", err, out)
	}
	_, _, err = runSplit(t, "lint", "--strict")
	if err == nil {
		t.Fatal("lint --strict passed with a warning")
	}
	if got, want := err.Error(), "lint failed on 1 warning (--strict)"; got != want {
		t.Errorf("lint --strict error = %q, want %q", got, want)
	}
}

// The description was one sentence of about 280 words that listed every
// check and hid the exit rule and how lint differs from validate (#4193).
func TestLint_HelpIsShortAndNamesValidateAndTheExitCode(t *testing.T) {
	long := newLintCmd().Long
	if words := len(strings.Fields(long)); words >= 80 {
		t.Errorf("lint description has %d words, want under 80:\n%s", words, long)
	}
	for _, want := range []string{"validate", "Exit code 1", "--strict", "agnostic-ai explain", "https://agnostic-ai.org/docs/cli-reference/lint-codes/"} {
		if !strings.Contains(long, want) {
			t.Errorf("lint description lacks %q:\n%s", want, long)
		}
	}
}
