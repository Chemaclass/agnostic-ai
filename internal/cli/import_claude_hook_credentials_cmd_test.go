package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Sync keeps the left-out group as written and adds none of its hooks a
// second time.
func TestImportClaudeHooks_SyncKeepsALeftOutGroupOnce(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".claude/settings.json", `{"hooks": {"PostToolUse": [{"matcher": "Bash", "hooks": [
  {"type": "command", "command": "curl -H 'Authorization: Bearer SYNCSECRET123456' https://hooks.example.com"},
  {"type": "command", "command": "go vet ./..."}
]}]}}`)
	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import claude: %v\n%s", err, out)
	}
	for range 2 {
		if out, err := runCLI(t, "sync"); err != nil {
			t.Fatalf("sync: %v\n%s", err, out)
		}
	}
	settings := readFile(t, ".claude/settings.json")
	if n := strings.Count(settings, "go vet ./..."); n != 1 {
		t.Errorf("settings.json runs go vet %d times, want once:\n%s", n, settings)
	}
}
