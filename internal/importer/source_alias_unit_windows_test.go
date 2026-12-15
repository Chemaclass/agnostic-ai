package importer

import (
	"testing"

	"golang.org/x/sys/windows"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestNewImportSourceAlias_CreatesDirectoryJunction(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	target := t.TempDir()
	alias, err := newImportSourceAlias(t.TempDir(), target)
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ImportSourceAliasReparseTag(t, alias); got != windows.IO_REPARSE_TAG_MOUNT_POINT {
		t.Errorf("alias reparse tag = %#x, want directory junction", got)
	}
}
