package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const oneLineMCPFile = `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server"]}}}` + "\n"

// The sync inside use writes .mcp.json again with other spacing. The
// import of the same run read every server, so nothing is lost and no
// hand edit is reported (#4188).
func TestUse_DoesNotCallItsOwnImportAHandEdit(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	writeFile(t, ".mcp.json", oneLineMCPFile)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); strings.Contains(all, "overwrote a hand edit") {
		t.Errorf("use reported its own import as a hand edit:\n%s", all)
	}
	if _, err := os.Stat(".mcp.json.bak"); err == nil {
		t.Error("use kept a .mcp.json.bak of a file whose servers it imported")
	}
	if got := readFile(t, ".agnostic-ai/mcps/fs.yaml"); !strings.Contains(got, "fs-server") {
		t.Errorf("the server was not imported:\n%s", got)
	}
	if got := readFile(t, ".mcp.json"); !strings.Contains(got, "fs-server") {
		t.Errorf(".mcp.json lost the server:\n%s", got)
	}
}

// A hand edit made to a generated file before the run is still kept as
// a backup and reported.
func TestUse_StillReportsAHandEditMadeBeforeTheRun(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	writeFile(t, ".mcp.json", oneLineMCPFile)
	if out, err := runCLI(t, "use", "claude"); err != nil {
		t.Fatalf("use claude: %v\n%s", err, out)
	}
	edited := strings.Replace(readFile(t, ".mcp.json"), "fs-server", "my-own-server", 1)
	writeFile(t, ".mcp.json", edited)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the hand edit it wrote over:\n%s", all)
	}
	if got := readFile(t, ".mcp.json.bak"); got != edited {
		t.Errorf(".mcp.json.bak = %q, want the hand edit", got)
	}
}

// A file the import read in another form loses bytes when the sync
// writes it again, so its backup and the report stay.
func TestUse_KeepsABackupWhenTheImportChangedTheServers(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	original := `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server"],"env":{"API_KEY":"sk-live-0123456789abcdef0123456789"}}}}` + "\n"
	writeFile(t, ".mcp.json", original)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	all := out + log.String()
	if strings.Contains(all, "sk-live-0123456789abcdef0123456789") {
		t.Errorf("use printed the secret:\n%s", all)
	}
	if strings.Contains(readFile(t, ".mcp.json"), "sk-live-") {
		t.Fatal("the import kept the literal key; pick an input the import changes")
	}
	if !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the file it wrote over:\n%s", all)
	}
	if got := readFile(t, ".mcp.json.bak"); got != original {
		t.Errorf(".mcp.json.bak = %q, want the original file", got)
	}
}
