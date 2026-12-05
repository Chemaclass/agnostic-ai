//go:build unix

package emit

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

// A hook script that is a pipe is a refusal that names it, not a script
// that is not found.
func TestReadHookCandidate_RefusesAPipe(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "h.sh")
	if err := syscall.Mkfifo(script, 0o755); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	_, _, found, err := readHookCandidate(script, script, []string{dir})
	if found || !errors.Is(err, config.ErrNotRegularFile) {
		t.Fatalf("want a pipe refusal, got found=%v err=%v", found, err)
	}
}
