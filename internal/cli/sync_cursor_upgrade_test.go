package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Before #4215, sync wrote a shared PreToolUse hook to .cursor/hooks.json
// under PreToolUse, beside the sessionStart hook that names the target.
// The next sync drops that entry, but Cursor still runs the Claude Code
// copy, which reads AGNOSTIC_AI_TARGET, so the sessionStart hook stays.
func TestSync_CursorUpgradeKeepsTheTargetHookForAClaudeCopy(t *testing.T) {
	const hooksFile = ".cursor/hooks.json"
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\n")
	spec := filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml")
	// The same entry under preToolUse, then renamed, gives the file and
	// the ownership record an older release left.
	writeFile(t, spec, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: ./guard.sh\nx-cursor:\n  event: preToolUse\n")
	runSyncOK(t, "--gitignore=off")
	writeOldRelease(t, hooksFile)

	writeFile(t, spec, "name: guard\nevent: PreToolUse\nmatcher: Bash\ncommand: ./guard.sh\n")
	runSyncOK(t, "--gitignore=off")
	got := readJSONMap(t, hooksFile)
	hooks, _ := got["hooks"].(map[string]any)
	if _, stale := hooks["PreToolUse"]; stale || len(hooks) != 1 || !strings.Contains(readUpgradeText(t, hooksFile), `AGNOSTIC_AI_TARGET`) {
		t.Errorf("hooks file = %#v, want only the sessionStart target hook", got)
	}
}

// writeOldRelease renames preToolUse to PreToolUse in the hooks file and
// in the sync state, as the release before #4215 wrote them.
func writeOldRelease(t *testing.T, hooksFile string) {
	t.Helper()
	before, err := os.ReadFile(hooksFile)
	if err != nil {
		t.Fatal(err)
	}
	after := []byte(strings.ReplaceAll(string(before), `"preToolUse"`, `"PreToolUse"`))
	writeFile(t, hooksFile, string(after))
	state := filepath.Join(".agnostic-ai", ".sync-state")
	raw, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), `"preToolUse"`, `"PreToolUse"`)
	text = strings.ReplaceAll(text, upgradeFileSum(before), upgradeFileSum(after))
	writeFile(t, state, text)
}

func upgradeFileSum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func readUpgradeText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
