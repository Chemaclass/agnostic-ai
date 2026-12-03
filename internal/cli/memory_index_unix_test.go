//go:build unix

package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const memoryIndexLimitEnv = "AGNOSTIC_AI_MEMORY_INDEX_SIZE_LIMIT"

func TestMemoryIndexSizeLimitHelperProcess(t *testing.T) {
	if os.Getenv(memoryIndexLimitEnv) == "" {
		t.Skip("helper process")
	}
	limitFileSize(t, 102_400)
	out, err := runRoot(t, "memory", "index")
	if !errors.Is(err, syscall.EFBIG) || !strings.Contains(err.Error(), memoryIndexFile) {
		t.Fatalf("memory index: %v, want a file size error naming %s\n%s", err, memoryIndexFile, out)
	}
}

func TestMemoryIndex_PreservesIndexWhenWriteExceedsSizeLimit(t *testing.T) {
	dir := t.TempDir()
	store := defaultMemoryStores[0]
	const size = 194_448
	before := strings.Repeat("x", size-1) + "\n"
	writeStore(t, filepath.Join(dir, store.dir), map[string]string{
		memoryIndexFile: before,
		"ci.md":         ciFact,
	})

	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMemoryIndexSizeLimitHelperProcess$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), memoryIndexLimitEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("size limit subprocess: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(dir, store.indexPath())); got != before {
		t.Errorf("failed rebuild left %d bytes, want the previous %d bytes unchanged", len(got), len(before))
	}
}
