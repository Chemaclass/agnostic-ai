package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A spec no enabled target reads is one finding. doctor printed it under
// "Unsupported spec kinds" as a failure and under "Spec health" as a
// warning.
func TestDoctor_ReportsASpecNoTargetReadsOnce(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "---\nname: r\n---\nbody\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "main.md"), "node_modules/\n")
	syncProject(t)

	out, err := runDoctor(t, "--checks", "project")
	if err != nil {
		t.Fatalf("a lint warning must not fail doctor: %v\n%s", err, out)
	}
	path := filepath.Join(".agnostic-ai", "ignore", "main.md")
	if got := strings.Count(out, path); got != 1 {
		t.Errorf("doctor named %s %d times, want once:\n%s", path, got, out)
	}
	if !strings.Contains(out, "! LINT004 [warn] "+path) {
		t.Errorf("doctor should keep the lint finding, which --json and the next step count:\n%s", out)
	}
	if !strings.Contains(out, "Review spec findings: agnostic-ai lint") {
		t.Errorf("the next step should point at lint:\n%s", out)
	}
}
