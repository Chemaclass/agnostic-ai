package importer

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A newer release that writes the ledger while import waits must still
// stop import's records.
func TestRecordImportedSpecFiles_RefusesALedgerFromANewerRelease(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, ledger.StateFilePath("."), `{"version":99}`)

	if err := recordImportedSpecFiles(".", nil, nil, nil); err == nil || !strings.Contains(err.Error(), "newer agnostic-ai") {
		t.Errorf("recordImportedSpecFiles must refuse the ledger, got %v", err)
	}
}
