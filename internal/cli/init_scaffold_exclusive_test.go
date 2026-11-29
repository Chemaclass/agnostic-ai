package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// The check for an existing config and the write are apart in time. A
// link placed at the config path in between must not be written through.
func TestWriteScaffold_DoesNotWriteThroughALinkAtTheConfigPath(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "elsewhere.yaml")
	cfgPath := filepath.Join(root, config.ConfigFileName)
	if err := os.Symlink(target, cfgPath); err != nil {
		t.Skip("symlinks are not available:", err)
	}
	err := writeScaffold(scaffoldOptions{Root: root, Base: defaultBaseDir, Targets: []string{"claude"}}, cfgPath)
	if err == nil {
		t.Fatal("the scaffold must refuse a path that already holds a link")
	}
	if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
		t.Errorf("the config was written through the link (%v)", statErr)
	}
}
