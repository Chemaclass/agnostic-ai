package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func quietDoctorProject(t *testing.T, mcp string) string {
	t.Helper()
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "---\nname: r\ndescription: Style.\nglobs: \"*.go\"\n---\nbody\n")
	if mcp != "" {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "db.yaml"), mcp)
	}
	syncProject(t)
	return dir
}

func TestDoctorQuiet_PrintsNothingOnAHealthyProject(t *testing.T) {
	quietDoctorProject(t, "")

	out, err := runDoctorWithLog(t, "--checks", "project", "-q")
	if err != nil {
		t.Fatalf("doctor -q: %v\n%s", err, out)
	}
	if out != "" {
		t.Errorf("doctor -q on a healthy project must print nothing, got:\n%s", out)
	}
}

func TestDoctorQuiet_KeepsFindingsAndTheNextStep(t *testing.T) {
	quietDoctorProject(t, "name: db\ncommand: no-such-binary-for-this-test\n")

	out, err := runDoctorWithLog(t, "--checks", "project", "-q")
	if err != nil {
		t.Fatalf("a missing MCP command must not fail doctor: %v\n%s", err, out)
	}
	want := "\nMCP command resolution:\n" +
		"  ✗ db (no-such-binary-for-this-test) not found on PATH. Install or expose \"no-such-binary-for-this-test\" on PATH.\n" +
		"\nNext step:\n" +
		"  Install the MCP server commands missing from PATH, as listed above\n"
	if out != want {
		t.Errorf("doctor -q printed:\n%s\nwant:\n%s", out, want)
	}
}

// Drift fails doctor, so -q must still say which files drifted.
func TestDoctorQuiet_KeepsTheDriftDetail(t *testing.T) {
	dir := quietDoctorProject(t, "")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "new.md"), "---\nname: new\ndescription: New.\nglobs: \"*.go\"\n---\nbody\n")

	out, err := runDoctorWithLog(t, "--checks", "project", "-q")
	if err == nil {
		t.Fatalf("drift must fail doctor -q:\n%s", out)
	}
	for _, want := range []string{"\nSync drift:\n", "1 file missing", filepath.Join(".claude", "rules", "new.md"), "\nNext step:\n  Emit missing or stale files: agnostic-ai sync\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor -q left out %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "✓") {
		t.Errorf("doctor -q printed a passing check:\n%s", out)
	}
}

// Without -q the report is unchanged.
func TestDoctor_KeepsPassingChecksWithoutQuiet(t *testing.T) {
	quietDoctorProject(t, "")

	out, err := runDoctorWithLog(t, "--checks", "project")
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	for _, want := range []string{"Installed AI CLIs:", "  ✓ agnostic-ai.yaml valid", "  ✓ generated files in sync", "All checks passed. Nothing to do."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestDoctorQuietWriter_DropsPassingLinesAndEmptySections(t *testing.T) {
	var out strings.Builder
	w := newDoctorQuietWriter(&out)
	report := "\nConfig:\n  ✓ valid\n\nUnmanaged config:\n  ✓ one\n    → detail of the passing line\n  ✗ CLAUDE.md\n    → adopt with: agnostic-ai import claude\n" +
		"\nSync drift:\n✗ claude: drift\n    1 file missing:\n      - a.md\n\nHook script divergence:\n  ✓ none\n\nNext step:\n  Run sync"
	// Writes split inside a line must not change the result.
	for _, chunk := range strings.SplitAfter(report, "i") {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.flush(); err != nil {
		t.Fatal(err)
	}
	want := "\nUnmanaged config:\n  ✗ CLAUDE.md\n    → adopt with: agnostic-ai import claude\n" +
		"\nSync drift:\n✗ claude: drift\n    1 file missing:\n      - a.md\n\nNext step:\n  Run sync"
	if out.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", out.String(), want)
	}
}
