package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Two migrations that rewrite one file were both planned from the file
// as it was. The first wrote, the second then found the file "changed
// since the plan", and the run stopped half done.
func TestMigrate_TwoMigrationsOnOneFileBothApply(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	path := filepath.Join(dir, ".agnostic-ai", "mcps", "db.yaml")
	writeFile(t, path, "name: db\ncommand: dbtool\nexperimental_environment: local\nenv:\n  API_TOKEN: ghp_abcdefghijklmnopqrstuvwxyz0123456789\n")

	out, err := runCLI(t, "migrate")
	if err != nil || strings.Contains(out, "changed since the plan") {
		t.Fatalf("migrate must apply both: %v\n%s", err, out)
	}
	got := readFile(t, path)
	if !strings.Contains(got, "environment_id: local") || strings.Contains(got, "experimental_environment") || !strings.Contains(got, "API_TOKEN: ${API_TOKEN}") {
		t.Errorf("both rewrites must land:\n%s", got)
	}
	if out, err := runCLI(t, "migrate"); err != nil || !strings.Contains(out, "no migrations apply") {
		t.Errorf("a second run must find nothing left: %v\n%s", err, out)
	}
}
