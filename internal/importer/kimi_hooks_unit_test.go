package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kimi"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportKimi_HookCredentialReferencesStayReferences(t *testing.T) {
	dir := testutil.TempCwd(t)
	command := "curl --api-key ${API_KEY} https://example.com"
	records, err := kimi.New().UserHookRecordsForPlatform([]spec.Entry{{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "Stop", "command": command}}}, ".kimi-code/hooks", "windows", adapters.DiscardNotes)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "hooks")
	if err := importKimiHooks("profile/config.toml", records, dst); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d hook specs", len(entries))
	}
	got := readFile(t, filepath.Join(dst, entries[0].Name()))
	if !strings.Contains(got, command) || strings.Contains(got, "EncodedCommand") {
		t.Errorf("declared hook reference changed: %s", got)
	}
}

func TestImportKimi_ValidatesAllHooksBeforeCreatingSources(t *testing.T) {
	dir := testutil.TempCwd(t)
	dst := filepath.Join(dir, "hooks")
	records := []map[string]any{
		{"event": "Stop", "command": "safe-hook"},
		{"event": "Stop", "command": "curl --api-key fixtureKimiHook12345678 https://example.com"},
	}
	if err := importKimiHooks("profile/config.toml", records, dst); err == nil {
		t.Error("credential-bearing hook imported")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Errorf("failed validation created hook source directory: %v", err)
	}
}

func TestImportKimi_ReadsEventsAddedIn2120(t *testing.T) {
	dir := testutil.TempCwd(t)
	dst := filepath.Join(dir, "hooks")
	records := []map[string]any{
		{"event": "PostToolBatch", "command": "batch"},
		{"event": "CwdChanged", "command": "moved"},
	}
	if err := importKimiHooks("profile/config.toml", records, dst); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("got %d hook specs, want 2", len(entries))
	}
}
