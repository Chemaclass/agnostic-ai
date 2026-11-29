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

// Planning one file again must not plan the others again: a file no
// migration wrote keeps its first plan, so an edit made to it since
// still stops the run instead of being overwritten.
func TestMigrate_ReplanLeavesAnEditedSecondFileAlone(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	captureLogOut(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "a.yaml"), "name: a\ncommand: tool\nexperimental_environment: local\nenv:\n  API_TOKEN: ghp_abcdefghijklmnopqrstuvwxyz0123456789\n")
	other := filepath.Join(dir, ".agnostic-ai", "mcps", "b.yaml")
	writeFile(t, other, "name: b\ncommand: tool\nexperimental_environment: local\n")

	scope, err := resolveMigrationScope(false)
	if err != nil {
		t.Fatal(err)
	}
	pending := planMigrations(scope, specMigrations)
	edited := "name: b\ncommand: tool\nexperimental_environment: remote\n"
	writeFile(t, other, edited)

	if err := applyMigrations(scope, pending); err == nil || !strings.Contains(err.Error(), "changed since the plan") {
		t.Errorf("an edit since the plan must stop the run, got: %v", err)
	}
	if got := readFile(t, other); got != edited {
		t.Errorf("the edited file was overwritten:\n%s", got)
	}
}
