//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// The config takes its mode from the caller's umask, as a plain write
// does: a private umask must give a private file.
func TestWriteScaffold_ConfigModeFollowsTheUmask(t *testing.T) {
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	root := t.TempDir()
	cfgPath := filepath.Join(root, config.ConfigFileName)
	if err := writeScaffold(scaffoldOptions{Root: root, Base: defaultBaseDir, Targets: []string{"claude"}}, cfgPath); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("config mode = %o under umask 077, want 600", got)
	}
}
