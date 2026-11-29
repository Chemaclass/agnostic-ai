package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A scan that could not run is not a clean scan, in either mode.
func TestDoctor_SaysTheUnmanagedScanCouldNotRun(t *testing.T) {
	setupDoctorLintProject(t, nil)
	previous := scanUnmanagedConfig
	scanUnmanagedConfig = func(string, *config.Config) ([]unmanagedFinding, error) {
		return nil, errors.New("scan broke")
	}
	t.Cleanup(func() { scanUnmanagedConfig = previous })

	out, err := runDoctor(t, "--checks", "project")
	if err != nil {
		t.Fatalf("a scan that could not run must not fail doctor: %v\n%s", err, out)
	}
	if !strings.Contains(out, "\nUnmanaged config (on disk, not generated from .agnostic-ai/):\n  ! could not check: scan broke\n") {
		t.Errorf("text mode must say the scan could not run and why:\n%s", out)
	}
	if strings.Contains(out, "All checks passed") || strings.Contains(out, "✓ none found") {
		t.Errorf("doctor gave a clean verdict for a check that did not run:\n%s", out)
	}
	if !strings.Contains(out, "\nNext step:\n  Fix what stopped the unmanaged config check, as listed above, then run: agnostic-ai doctor\n") {
		t.Errorf("the next step must name the check that did not run:\n%s", out)
	}

	quiet, _ := runDoctor(t, "--checks", "project", "-q")
	if !strings.Contains(quiet, "  ! could not check: scan broke\n") {
		t.Errorf("doctor -q dropped the check that could not run:\n%s", quiet)
	}

	asJSON, _ := runRoot(t, "doctor", "--checks", "project", "--json")
	if !strings.Contains(asJSON, `"message": "unmanaged config: could not check: scan broke"`) {
		t.Errorf("doctor --json must say the scan could not run:\n%s", asJSON)
	}
}
