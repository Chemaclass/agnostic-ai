package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An unchecked `requires` is a check that did not run, so a project that
// is healthy otherwise must not end with "All checks passed".
func TestDoctor_DoesNotSayAllPassedWithAnUncheckedRequires(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\nrequires: \">=0.100.0\"\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "---\nname: r\ndescription: Style.\nglobs: \"*.go\"\n---\nbody\n")
	syncProjectOK(t)

	out, err := runDoctor(t, "--checks", "project")
	if err != nil {
		t.Fatalf("an unchecked requires must not fail doctor: %v\n%s", err, out)
	}
	if strings.Contains(out, "All checks passed") {
		t.Errorf("doctor gave a clean verdict with a check that did not run:\n%s", out)
	}
	want := "\nNext step:\n  The checks that ran passed. The version requirement was not checked on this build; use a release build to check it.\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("the next step should say what passed and what was not checked:\n%s", out)
	}

	quiet, _ := runDoctor(t, "--checks", "project", "-q")
	if !strings.HasSuffix(quiet, want) {
		t.Errorf("doctor -q must keep the closing line for a check that did not run:\n%s", quiet)
	}
}

func TestDoctorNextStep_NamesTheUncheckedRequiresBesideOtherFindings(t *testing.T) {
	got := nextStepText(doctorNextStepInput{lintFindings: 1, requiresUnchecked: true})
	want := "\nNext step:\n  Review spec findings: agnostic-ai lint\n  The version requirement was not checked on this build; use a release build to check it.\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
