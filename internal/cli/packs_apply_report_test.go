package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/filetxn"
	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestPackApplyReport_DryRunJSON(t *testing.T) {
	plan := packApplyPlan{name: "demo", actions: []packApplyAction{
		{Target: "claude", Path: ".mcp.json", Name: "example", Action: "add", Command: "demo", Args: []string{"mcp"}},
		{Target: "claude", Path: ".claude/skills/demo", Files: []string{".claude/skills/demo/SKILL.md"}, Action: "add"},
	}}
	var result bytes.Buffer
	request := packApplyRequest{json: true, dryRun: true}
	if err := printPackApply(&result, request, plan, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile(filepath.Join("testdata", "packs_apply_report.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result.Bytes(), expected) {
		t.Errorf("unexpected dry-run report:\n%s", &result)
	}
}

func TestPackApplyRemove_RefusesSyncOwnedFiles(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	changes := []filetxn.Change{{Path: ".mcp.json", Remove: true}}
	if err := refuseSyncOwnedPackChanges(dir, root, changes); err != nil {
		t.Fatalf("no sync ledger: %v", err)
	}
	path := ledger.StateFilePath(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(ledger.SyncStateFile{Version: ledger.SyncStateVersion, Outputs: []string{".mcp.json"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := refuseSyncOwnedPackChanges(dir, root, changes); err == nil {
		t.Error("pack removal allowed a file recorded by sync")
	}
}

func TestPackApplyReportsMissingCommandCandidate(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "demo-pack", "mcps", "example.yaml"), `
name: example
type: stdio
command-candidates:
  - command: ./bin/example
`)
	out, err := runCLI(t, "packs", "apply", "./demo-pack", "--targets", "claude")
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if !strings.Contains(out, `MCP server "example" has no usable command candidate`) {
		t.Errorf("missing candidate diagnostic:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(root, ".mcp.json")); !os.IsNotExist(err) {
		t.Errorf("missing candidate should leave the MCP file absent, got %v", err)
	}
}
