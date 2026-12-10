package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
)

// An upgrade that moves a vendor alias prints the move once, so the Codex
// files that change under an unchanged spec are explained (#1578).
func TestSync_NotesAnAliasThatMovesOnce(t *testing.T) {
	dir := budgetProject(t, "targets: [codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "model: sol\n")
	if out := syncOutput(t); strings.Contains(out, "now resolves") {
		t.Errorf("a first sync has nothing to compare:\n%s", out)
	}
	if got := readStateFile(dir).ModelAliases["codex"]["sol"]; got != "gpt-6.1-sol" {
		t.Fatalf("state records sol as %q, want gpt-6.1-sol", got)
	}
	seedModelAlias(t, dir, "codex", "sol", "gpt-6-sol")

	if out := syncOutput(t); !strings.Contains(out, "codex: sol now resolves to gpt-6.1-sol (was gpt-6-sol)") {
		t.Errorf("sync must note the moved alias:\n%s", out)
	}
	if out := syncOutput(t); strings.Contains(out, "now resolves") {
		t.Errorf("a second sync must stay quiet:\n%s", out)
	}
}

// sync --json prints no notes, so it keeps the recorded resolution for
// the next text sync to report.
func TestSyncJSON_KeepsTheAliasRecordForTheNextSync(t *testing.T) {
	dir := budgetProject(t, "targets: [codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "model: sol\n")
	syncOutput(t)
	seedModelAlias(t, dir, "codex", "sol", "gpt-6-sol")

	if out, err := runCLI(t, "sync", "--json"); err != nil {
		t.Fatalf("sync --json: %v\n%s", err, out)
	}

	if out := syncOutput(t); !strings.Contains(out, "codex: sol now resolves to gpt-6.1-sol (was gpt-6-sol)") {
		t.Errorf("the text sync after sync --json must note the moved alias:\n%s", out)
	}
}

func seedModelAlias(t *testing.T, dir, target, alias, model string) {
	t.Helper()
	state := readStateFile(dir)
	state.ModelAliases = map[string]map[string]string{target: {alias: model}}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ledger.StateFilePath(dir), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// --quiet prints no notes, so a moved alias waits for the next sync that
// does, while a new alias is recorded as the baseline.
func TestSync_QuietKeepsAMovedAliasForTheNextSync(t *testing.T) {
	dir := budgetProject(t, "targets: [codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "model: sol\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "agents", "scout.md"), "---\nname: scout\ndescription: Scout.\nmodel: luna\n---\nScout.\n")
	syncOutput(t)
	seedModelAlias(t, dir, "codex", "sol", "gpt-6-sol")

	if out := syncOutput(t, "--quiet"); strings.Contains(out, "now resolves") {
		t.Errorf("--quiet must print no note:\n%s", out)
	}
	if got := readStateFile(dir).ModelAliases["codex"]["luna"]; got != "gpt-6-luna" {
		t.Errorf("--quiet records luna as %q, want the gpt-6-luna baseline", got)
	}

	if out := syncOutput(t); !strings.Contains(out, "codex: sol now resolves to gpt-6.1-sol (was gpt-6-sol)") {
		t.Errorf("the sync after --quiet must note the moved alias:\n%s", out)
	}
}

// A sync that does not emit codex, or writes nothing, keeps its record.
func TestSync_PartialAndDryRunKeepAnotherTargetsAliasRecord(t *testing.T) {
	dir := budgetProject(t, "targets: [claude, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "model: {claude: sonnet, codex: sol}\n")
	syncOutput(t)
	seedModelAlias(t, dir, "codex", "sol", "gpt-6-sol")

	syncOutput(t, "--target", "claude")
	syncOutput(t, "--dry-run")
	if got := readStateFile(dir).ModelAliases["codex"]["sol"]; got != "gpt-6-sol" {
		t.Errorf("record = %q after a claude-only sync and a dry run, want gpt-6-sol", got)
	}

	if out := syncOutput(t); !strings.Contains(out, "codex: sol now resolves to gpt-6.1-sol (was gpt-6-sol)") {
		t.Errorf("the next full sync must note the moved alias:\n%s", out)
	}
}

// prefer-spec renders every configured target to pick collision winners,
// so a claude-only sync resolves codex aliases too. It must not note a
// move for codex, which it does not write; the next codex sync does.
func TestSync_PreferSpecPartialRunLeavesAnotherTargetsAliasMove(t *testing.T) {
	dir := budgetProject(t, "targets: [claude, codex]\nsync:\n  collision-policy: prefer-spec\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "settings", "team.yaml"), "model: {claude: sonnet, codex: sol}\n")
	syncOutput(t)
	seedModelAlias(t, dir, "codex", "sol", "gpt-6-sol")

	if out := syncOutput(t, "--target", "claude"); strings.Contains(out, "codex: sol now resolves") {
		t.Errorf("a claude-only sync noted a codex alias move:\n%s", out)
	}
	if got := readStateFile(dir).ModelAliases["codex"]["sol"]; got != "gpt-6-sol" {
		t.Errorf("record = %q after a claude-only sync, want gpt-6-sol", got)
	}
	if out := syncOutput(t, "--target", "codex"); !strings.Contains(out, "codex: sol now resolves to gpt-6.1-sol (was gpt-6-sol)") {
		t.Errorf("the next codex sync must note the moved alias:\n%s", out)
	}
}
