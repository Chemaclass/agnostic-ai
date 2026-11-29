package cli

import (
	"bytes"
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

// runDoctorReport runs doctor and returns what goes to stdout: the report
// and the drift lines. Stderr is dropped.
func runDoctorReport(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	previous := logOut
	logOut = &out
	t.Cleanup(func() { logOut = previous })
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"doctor"}, args...))
	_ = root.Execute()
	return out.String()
}

// A project that fails every section it can: -q must print each finding
// with its detail lines, exactly as the full report does, and no more.
func TestDoctorQuiet_KeepsEveryFindingAndItsDetail(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex]\nrequires: \">=0.100.0\"\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "---\nname: r\ndescription: Style.\nglobs: \"*.go\"\n---\nbody\n")
	// A spec no enabled target reads.
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "main.md"), "node_modules/\n")
	// A server whose command is missing and whose variable is unset. Its
	// name starts with the passing mark, which must not hide the line.
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "db.yaml"),
		"name: ✓db\ncommand: no-such-binary-for-this-test\nenv:\n  AA_TEST_UNSET_KEY: ${AA_TEST_UNSET_KEY}\n")
	syncProjectOK(t)
	// An unmanaged file, then drift.
	writeFile(t, filepath.Join(dir, ".cursor", "rules", "legacy.mdc"), "---\ndescription: x\n---\n\nold rule\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "new.md"), "---\nname: new\ndescription: New.\nglobs: \"*.go\"\n---\nbody\n")

	full := runDoctorReport(t, "--checks", "project")
	quiet := runDoctorReport(t, "--checks", "project", "-q")

	var want strings.Builder
	for _, section := range strings.Split(strings.Trim(full, "\n"), "\n\n") {
		lines := strings.Split(section, "\n")
		routine := lines[0] == "Installed AI CLIs:" || len(lines) > 1 && strings.HasPrefix(lines[1], "  SKIPPED:")
		kept := lines[:1]
		for _, line := range lines[1:] {
			if !strings.HasPrefix(line, "  ✓") {
				kept = append(kept, line)
			}
		}
		if !routine && len(kept) > 1 {
			want.WriteString("\n" + strings.Join(kept, "\n") + "\n")
		}
	}
	if quiet != want.String() {
		t.Errorf("doctor -q printed:\n%s\nwant the findings of the full report:\n%s", quiet, want.String())
	}
	for _, finding := range []string{
		"\nConfig:\n  ! agnostic-ai.yaml: requires >=0.100.0 not checked:",
		"\nSpec health:\n  ! LINT004 [warn] " + filepath.Join(".agnostic-ai", "ignore", "main.md"),
		"\n  1 finding: 0 errors, 1 warning\n",
		"\n  ✗ .cursor/rules/legacy.mdc\n    → adopt with: ",
		"\nSync drift:\n✗ claude: drift\n    1 file missing (run `agnostic-ai sync` to create):\n      - " + filepath.Join(".claude", "rules", "new.md") + "\n",
		"\nMCP command resolution:\n  ✗ ✓db (no-such-binary-for-this-test) not found on PATH.",
		"\nMCP environment references:\n  ✗ ✓db reads AA_TEST_UNSET_KEY, unset in this shell.",
		"\nNext step:\n  Emit missing or stale files: agnostic-ai sync\n",
	} {
		if !strings.Contains(quiet, finding) {
			t.Errorf("doctor -q left out %q:\n%s", finding, quiet)
		}
	}
	if strings.Contains(quiet, "\n  ✓") {
		t.Errorf("doctor -q printed a passing check:\n%s", quiet)
	}
}
