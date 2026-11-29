package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// memorySubfolderProject makes a project with one unlinked project fact
// and changes into a folder below its root.
func memorySubfolderProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.Chdir(t, root)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeMemory(t, root, ".agnostic-ai/memory", map[string]string{
		"tabs.md": "---\nname: Tabs\ndescription: Use tabs\n---\nUse tabs.\n",
	})
	sub := filepath.Join(root, ".agnostic-ai", "rules")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, sub)
	return root
}

func TestMemoryList_FindsTheProjectFromASubfolder(t *testing.T) {
	memorySubfolderProject(t)

	out, err := runRoot(t, "memory", "list")

	if err != nil {
		t.Fatalf("memory list: %v\n%s", err, out)
	}
	if !strings.Contains(out, "project") || !strings.Contains(out, "Tabs") {
		t.Errorf("memory list from a subfolder must print the fact:\n%s", out)
	}
}

func TestMemoryLint_FindsTheProjectFromASubfolder(t *testing.T) {
	memorySubfolderProject(t)

	out, err := runRoot(t, "memory", "lint")

	if err != nil {
		t.Fatalf("memory lint: %v\n%s", err, out)
	}
	if !strings.Contains(out, "LINT041") || !strings.Contains(filepath.ToSlash(out), "../../.agnostic-ai/memory/tabs.md") {
		t.Errorf("memory lint from a subfolder must report LINT041 on the fact:\n%s", out)
	}
}

func TestMemoryIndex_WritesTheRootIndexFromASubfolder(t *testing.T) {
	root := memorySubfolderProject(t)

	out, err := runRoot(t, "memory", "index")

	if err != nil {
		t.Fatalf("memory index: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(root, ".agnostic-ai", "memory", "MEMORY.md"))
	if err != nil || string(got) != "- [Tabs](tabs.md): Use tabs\n" {
		t.Errorf("index = %q, err=%v", got, err)
	}
	if _, err := os.Stat(".agnostic-ai"); err == nil {
		t.Error("memory index must not create a store in the subfolder")
	}
}

func TestMemoryList_KeepsTheWorkingDirectoryStoreWithNoProject(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.Chdir(t, dir)
	writeMemory(t, dir, ".agnostic-ai/memory", map[string]string{"tabs.md": memoryFact("Tabs", "project", "Use tabs")})

	out, err := runRoot(t, "memory", "list")

	if err != nil || !strings.Contains(out, "Tabs") {
		t.Errorf("memory list = %q, err=%v", out, err)
	}
}
