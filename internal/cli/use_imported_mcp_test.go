package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An edit saved after use compared the file and before the sync wrote
// it is kept as a backup and reported (#4188).
func TestUse_KeepsAnEditSavedBetweenTheComparisonAndTheWrite(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	writeFile(t, ".mcp.json", oneLineMCPFile)
	edited := `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server"]},"late":{"command":"late-server"}}}` + "\n"
	afterImportedMCPComparison = func(path string) {
		if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
			t.Errorf("edit %s: %v", path, err)
		}
	}
	t.Cleanup(func() { afterImportedMCPComparison = nil })
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the edit it wrote over:\n%s", all)
	}
	if data, err := os.ReadFile(".mcp.json.bak"); err != nil || string(data) != edited {
		t.Errorf(".mcp.json.bak = %q (%v), want the late edit", data, err)
	}
}
