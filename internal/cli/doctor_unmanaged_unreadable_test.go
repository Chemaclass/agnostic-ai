package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The real scanner walks the project for scoped files. A folder it cannot
// read leaves the scan incomplete: doctor keeps what the other checks
// found and says which folder stopped it, in text and in JSON.
func TestDoctor_KeepsFindingsWhenAFolderStopsTheUnmanagedScan(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder the test cannot read")
	}
	setupDoctorLintProject(t, nil)
	writeFile(t, filepath.Join(".cursor", "rules", "legacy.mdc"), "---\ndescription: x\n---\n\nold rule\n")

	// A folder that does not exist is not an error.
	if out, _ := runDoctor(t, "--checks", "project"); strings.Contains(out, "could not check") {
		t.Fatalf("a readable project must scan cleanly:\n%s", out)
	}

	if err := os.Mkdir("locked", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("locked", 0o755) })

	out, _ := runDoctor(t, "--checks", "project")
	for _, want := range []string{
		"  ✗ .cursor/rules/legacy.mdc\n",
		"  ! could not check: locked: permission denied\n",
		"  Fix what stopped the unmanaged config check, as listed above, then run: agnostic-ai doctor\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("text mode left out %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "All checks passed") || strings.Contains(out, "✓ none found") {
		t.Errorf("doctor gave a clean verdict for a scan that did not finish:\n%s", out)
	}

	asJSON, _ := runRoot(t, "doctor", "--checks", "project", "--json")
	for _, want := range []string{
		`"path": ".cursor/rules/legacy.mdc"`,
		`"message": "unmanaged config: could not check: locked: permission denied"`,
	} {
		if !strings.Contains(asJSON, want) {
			t.Errorf("doctor --json left out %s:\n%s", want, asJSON)
		}
	}
}
