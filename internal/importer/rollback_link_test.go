package importer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportTransactionRollback_KeepsALinkToAMissingFolderAndRemovesWhatItCreated(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "linked")
	testutil.SymlinkOrSkip(t, filepath.Join(dir, "missing"), link)
	created := filepath.Join(dir, "new", "deeper")
	txn := &importTransaction{files: map[string]*savedImportFile{}}

	txn.saveDirs(link)
	txn.saveDirs(created)
	if err := os.MkdirAll(created, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := txn.rollback(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the rollback removed the link: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "new")); !os.IsNotExist(err) {
		t.Errorf("the rollback kept a folder the run created: %v", err)
	}
}
