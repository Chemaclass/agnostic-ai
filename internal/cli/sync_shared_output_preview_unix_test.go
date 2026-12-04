//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSyncPreview_RefusesChangesToHardLinkedOutput(t *testing.T) {
	testutil.TempCwd(t)
	const source = ".agnostic-ai/rules/shared.md"
	const output = ".claude/rules/shared.md"
	const other = "notes.md"
	const rule = "---\nname: shared\ndescription: Shared rule.\n---\n"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, source, rule+"First version.\n")
	runSyncOK(t)
	original := readFile(t, output)
	originalInfo, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(output, other); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	ledger := readFile(t, ".agnostic-ai/.sync-state")
	runSyncOK(t, "--dry-run")
	runSyncOK(t, "--check")

	writeFile(t, source, rule+"Second version.\n")
	runSyncOK(t, "--plan")
	for _, flags := range [][]string{
		{"--dry-run"}, {"--dry-run", "--diff"}, {"--dry-run", "--json"},
		{"--check"}, {"--check", "--plan"}, {"--check", "--json"},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			args := append([]string{"sync"}, flags...)
			var stdout string
			var err error
			jsonOut := flags[len(flags)-1] == "--json"
			if jsonOut {
				stdout, err = runSyncStdout(t, args...)
			} else {
				stdout, err = runCLI(t, args...)
			}
			if err == nil || !strings.Contains(err.Error(), output) || !strings.Contains(err.Error(), "another hard link") {
				t.Errorf("sync %v = %v, want the refusal for %s\n%s", flags, err, output, stdout)
			}
			if strings.Contains(stdout, "to reconcile, run:") {
				t.Errorf("sync %v suggests a sync that would fail:\n%s", flags, stdout)
			}
			if jsonOut {
				var result syncJSONOutput
				if err := json.Unmarshal([]byte(stdout), &result); err != nil || len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, output) {
					t.Errorf("sync %v emitted no JSON refusal for %s: %v\n%s", flags, output, err, stdout)
				}
				if _, ok := recordFor(result.Writes, output); ok {
					t.Errorf("sync %v reports a write to the refused output", flags)
				}
			}
			if current, err := os.Stat(output); err != nil || !os.SameFile(originalInfo, current) {
				t.Errorf("sync %v replaced the output inode: %v", flags, err)
			}
			if got := readFile(t, output); got != original {
				t.Errorf("output changed: %q", got)
			}
			if got := readFile(t, other); got != original {
				t.Errorf("other link changed: %q", got)
			}
			if got := readFile(t, ".agnostic-ai/.sync-state"); got != ledger {
				t.Error("sync preview rewrote the state file")
			}
			if _, err := os.Lstat(output + ".bak"); !os.IsNotExist(err) {
				t.Errorf("sync preview created a backup: %v", err)
			}
		})
	}
}

func TestSyncPreview_KeepsHardLinkedEditWhenBackupAlreadyExists(t *testing.T) {
	testutil.TempCwd(t)
	const output = ".claude/rules/shared.md"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/rules/shared.md", "---\nname: shared\ndescription: Shared rule.\n---\nOriginal text.\n")
	runSyncOK(t)
	writeFile(t, output, "Edited text.\n")
	if err := os.Link(output, output+".bak"); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	runSyncOK(t, "--dry-run")
	runSyncOK(t, "--dry-run", "--json")
	if _, err := runSyncStdout(t, "sync", "--check"); err == nil || !strings.Contains(err.Error(), "drift detected") {
		t.Errorf("--check should report ordinary drift for the kept edit, got %v", err)
	}
	runSyncOK(t)
	if got := readFile(t, output); got != "Edited text.\n" {
		t.Errorf("kept output = %q", got)
	}
}

func TestSyncPreview_KeepsHardLinkedMergedLeftoverWhenBackupAlreadyExists(t *testing.T) {
	syncedHookProject(t, func(s string) string {
		return strings.Replace(s, "{", "{\n  \"myKey\": 1,", 1)
	})
	const output = ".claude/settings.json"
	before := readFile(t, output)
	if err := os.Link(output, output+".bak"); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	runSyncOK(t, "--dry-run")
	runSyncOK(t, "--dry-run", "--json")
	runSyncOK(t)
	if got := readFile(t, output); got != before {
		t.Errorf("kept settings = %q", got)
	}
}

func TestSyncPreview_KeepsHardLinkedUnledgeredMCPWhenBackupAlreadyExists(t *testing.T) {
	testutil.TempCwd(t)
	const output = ".cursor/mcp.json"
	const before = "{\"mcpServers\":{\"sample\":{\"command\":\"echo\",\"args\":[\"old\"]}}}\n"
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cursor]\n")
	writeFile(t, ".agnostic-ai/mcps/sample.yaml", "name: sample\ncommand: echo\nargs: [new]\n")
	writeFile(t, output, before)
	if err := os.Link(output, output+".bak"); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	runSyncOK(t, "--dry-run")
	runSyncOK(t, "--dry-run", "--json")
	if _, err := runSyncStdout(t, "sync", "--check"); err == nil || !strings.Contains(err.Error(), "drift detected") {
		t.Errorf("--check should report ordinary drift for the kept MCP file, got %v", err)
	}
	runSyncOK(t)
	if got := readFile(t, output); got != before {
		t.Errorf("kept MCP file = %q", got)
	}
}
