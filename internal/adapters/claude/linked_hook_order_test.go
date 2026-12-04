package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The sidecar only orders keys sync already writes, so one linked out of
// the project is left unread instead of stopping sync.
func TestLoadCapturedHookOrder_LeavesASidecarLinkedOutOfTheProjectUnread(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "order.json")
	if err := os.WriteFile(outside, []byte(`{"after":"env","events":["Stop"]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.TempCwd(t)
	if err := os.MkdirAll(filepath.Dir(hookEventsOverlayPath), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, outside, hookEventsOverlayPath)

	if got := loadCapturedHookOrder(); got.After != "" || len(got.Events) != 0 {
		t.Errorf("read the linked sidecar: %+v", got)
	}
}
