package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A build that is no release cannot check `requires`. The warning broke
// the "Config" section: it started at column 0 between the header and
// the indented lines.
func TestDoctor_PrintsTheUncheckedRequiresInsideTheConfigSection(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nrequires: \">=0.100.0\"\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "---\nname: r\ndescription: Style.\nglobs: \"*.go\"\n---\nbody\n")
	syncProjectOK(t)

	out, err := runDoctor(t, "--checks", "project")
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	_, rest, found := strings.Cut(out, "\nConfig:\n")
	if !found {
		t.Fatalf("no Config section:\n%s", out)
	}
	section, _, _ := strings.Cut(rest, "\n\n")
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "  ") {
			t.Errorf("a Config line starts at column 0: %q\n%s", line, out)
		}
	}
	want := "  ! agnostic-ai.yaml: requires >=0.100.0 not checked: (devel) is not a release build\n  ✓ agnostic-ai.yaml valid"
	if !strings.Contains(section, want) {
		t.Errorf("the Config section should hold the unchecked requirement as a ! line:\n%s", out)
	}
	if strings.Contains(out, "All checks passed") {
		t.Errorf("doctor gave a clean verdict with a check that did not run:\n%s", out)
	}
	// Text mode says it once: the Config line stands in for the stderr
	// warning other commands print.
	if got := strings.Count(out, "not a release build"); got != 1 {
		t.Errorf("doctor said the requirement was unchecked %d times, want once:\n%s", got, out)
	}

	quiet, _ := runDoctor(t, "--checks", "project", "-q")
	if !strings.Contains(quiet, "\nConfig:\n  ! agnostic-ai.yaml: requires >=0.100.0 not checked: (devel) is not a release build\n") {
		t.Errorf("doctor -q must keep the check that could not run:\n%s", quiet)
	}
}

// doctor --json keeps the warning as it was, on stderr.
func TestDoctorJSON_KeepsTheRequiresWarningOnStderr(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nrequires: \">=0.100.0\"\n")
	syncProjectOK(t)

	out, err := runRoot(t, "doctor", "--checks", "project", "--json")
	if err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, out)
	}
	if strings.Contains(out, "release build") {
		t.Errorf("stdout must hold only the JSON:\n%s", out)
	}
	both, _ := runDoctor(t, "--checks", "project", "--json")
	if !strings.Contains(both, "warning: agnostic-ai.yaml: requires >=0.100.0, but (devel) is not a release build; not checked\n") {
		t.Errorf("doctor --json lost the stderr warning:\n%s", both)
	}
}
