package cli

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const noMemoryStoreNotice = "No memory store found in .agnostic-ai/memory/ or .agnostic-ai/local/memory/.\n"

func TestMemoryList_SaysWhenNoStoreExists(t *testing.T) {
	testutil.Chdir(t, t.TempDir())

	out, err := runRoot(t, "memory", "list")

	if err != nil || out != noMemoryStoreNotice {
		t.Errorf("memory list = %q, err=%v, want %q", out, err, noMemoryStoreNotice)
	}
}

func TestMemoryList_SaysWhenAStoreHasNoFacts(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	writeMemory(t, dir, ".agnostic-ai/memory", map[string]string{"MEMORY.md": ""})

	out, err := runRoot(t, "memory", "list")

	if err != nil || out != "No facts.\n" {
		t.Errorf("memory list = %q, err=%v, want %q", out, err, "No facts.\n")
	}
}

func TestMemoryIndex_SaysWhenNoStoreExists(t *testing.T) {
	testutil.Chdir(t, t.TempDir())

	out, err := runRoot(t, "memory", "index")

	if err != nil || out != noMemoryStoreNotice {
		t.Errorf("memory index = %q, err=%v, want %q", out, err, noMemoryStoreNotice)
	}
}

func TestMemoryListAndIndex_QuietPrintsNoNotice(t *testing.T) {
	testutil.Chdir(t, t.TempDir())

	for _, sub := range []string{"list", "index"} {
		if out, err := runRoot(t, "memory", sub, "-q"); err != nil || out != "" {
			t.Errorf("memory %s -q = %q, err=%v, want no output", sub, out, err)
		}
	}
}
