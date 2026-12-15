package importer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestLocalImportGuardRestore_KeepsALinkToAMissingFolderAndRemovesWhatItCreated(t *testing.T) {
	dir := t.TempDir()
	kindDir := filepath.Join(dir, "rules")
	link := filepath.Join(kindDir, "linked")
	testutil.SymlinkOrSkip(t, filepath.Join(dir, "missing"), link)
	created := filepath.Join(kindDir, "new", "deeper")
	g := &localImportGuard{dirs: map[string]spec.Kind{kindDir: spec.KindRule}, saved: map[string]*savedImportFile{}}

	g.created = g.appendMissingDirs(g.created, link)
	g.created = g.appendMissingDirs(g.created, created)
	if err := os.MkdirAll(created, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := g.restore(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the restore removed the link: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(kindDir, "new")); !os.IsNotExist(err) {
		t.Errorf("the restore kept a folder the run created: %v", err)
	}
}
