package projectfs

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestReadImportedFile_HoldsAFileOutsideTheProjectToTheCap(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	big := filepath.Join(outside, "big.md")
	testutil.WriteFile(t, big, strings.Repeat("a", MaxFileBytes+1))
	// Outside every repository, only the user-level config allows it.
	allowInUserConfig(t, outside)
	if _, err := ReadImportedFile(big, root); err == nil || !strings.Contains(err.Error(), "8388608") {
		t.Fatalf("want a size refusal, got %v", err)
	}
}
