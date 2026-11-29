package cli

import (
	"encoding/json"
	"os"
	"os/exec"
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

// repoModeCheckout makes a Git project with memory.personal: repo at dir,
// with one unlinked fact in its personal store, and returns that store.
func repoModeCheckout(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(dir, "agnostic-ai.local.yaml"), "memory:\n  personal: repo\n")
	stores, err := memoryStoresAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(stores[1].dir, "mine.md"), memoryFact("Mine", "user", "A personal fact"))
	return stores[1].dir
}

func TestMemoryIndex_RepoModeThroughALinkFromAnotherCheckout(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Join(base, "home"))
	other, app := filepath.Join(base, "work"), filepath.Join(base, "repos", "app")
	otherStore := repoModeCheckout(t, other)
	appStore := repoModeCheckout(t, app)
	if otherStore == appStore {
		t.Fatalf("both checkouts share the store %s", appStore)
	}
	if err := os.MkdirAll(filepath.Join(app, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(other, "alias")
	if err := os.Symlink(filepath.Join(app, "src"), alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	testutil.Chdir(t, alias)

	out, err := runRoot(t, "memory", "index")

	if err != nil {
		t.Fatalf("memory index: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(appStore, "MEMORY.md")); err != nil || string(got) != "- [Mine](mine.md): A personal fact\n" {
		t.Errorf("the linked project's index = %q, err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(otherStore, "MEMORY.md")); err == nil {
		t.Error("memory index rewrote the personal store of the checkout holding the link")
	}
	if want := filepath.ToSlash(filepath.Join(appStore, "MEMORY.md")) + ": rebuilt, 1 fact"; !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
}

func TestMemoryLint_SameSizeFindingAndStrictExitFromASubfolder(t *testing.T) {
	memoryHookProject(t, "")
	index, files := factIndex("team", 70, strings.Repeat("a", 90))
	writeMemory(t, ".", ".agnostic-ai/memory", withIndex(index, files))
	if err := os.MkdirAll(filepath.Join("pkg", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	sizeFinding := func() (string, error) {
		t.Helper()
		out, err := runRoot(t, "memory", "lint", "--strict", "--json")
		var got struct {
			Findings []struct{ Code, Message string }
		}
		if jsonErr := json.Unmarshal([]byte(out), &got); jsonErr != nil {
			t.Fatalf("invalid JSON: %v\n%s", jsonErr, out)
		}
		for _, f := range got.Findings {
			if f.Code == "LINT039" {
				return f.Message, err
			}
		}
		return "", err
	}
	atRoot, rootErr := sizeFinding()
	testutil.Chdir(t, filepath.Join("pkg", "deep"))

	below, belowErr := sizeFinding()

	if atRoot == "" || rootErr == nil {
		t.Fatalf("want LINT039 and a strict failure at the root, got %q, err=%v", atRoot, rootErr)
	}
	if below != atRoot {
		t.Errorf("subfolder finding = %q, want %q", below, atRoot)
	}
	if belowErr == nil {
		t.Error("memory lint --strict must fail from a subfolder as it does at the root")
	}
}

// gitCheckoutWithFact makes a Git checkout at dir whose project store
// holds one fact and an empty index, and returns the index path.
func gitCheckoutWithFact(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	writeMemory(t, dir, ".agnostic-ai/memory", map[string]string{
		"MEMORY.md": "",
		"fact.md":   memoryFact("Fact", "project", "A fact"),
	})
	return filepath.Join(dir, ".agnostic-ai", "memory", "MEMORY.md")
}

func TestMemoryIndex_NestedCheckoutKeepsItsOwnStore(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	outer := t.TempDir()
	outerIndex := gitCheckoutWithFact(t, outer)
	writeFile(t, filepath.Join(outer, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	inner := filepath.Join(outer, "vendor", "lib")
	innerIndex := gitCheckoutWithFact(t, inner)
	if err := os.MkdirAll(filepath.Join(inner, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{inner, filepath.Join(inner, "pkg")} {
		writeFile(t, innerIndex, "")
		testutil.Chdir(t, dir)

		out, err := runRoot(t, "memory", "index")

		if err != nil {
			t.Fatalf("memory index in %s: %v\n%s", dir, err, out)
		}
		if got, err := os.ReadFile(innerIndex); err != nil || string(got) != "- [Fact](fact.md): A fact\n" {
			t.Errorf("in %s the nested checkout's index = %q, err=%v", dir, got, err)
		}
		if got, err := os.ReadFile(outerIndex); err != nil || string(got) != "" {
			t.Errorf("in %s the outer index changed to %q, err=%v", dir, got, err)
		}
	}
}

func TestMemoryIndex_IgnoresInheritedGitVariables(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	other := t.TempDir()
	otherIndex := gitCheckoutWithFact(t, other)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	testutil.Chdir(t, t.TempDir())

	out, err := runRoot(t, "memory", "index")

	if err != nil {
		t.Fatalf("memory index: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(otherIndex); err != nil || string(got) != "" {
		t.Errorf("the checkout the Git variables name got its index rewritten: %q, err=%v", got, err)
	}
	if out != noMemoryStoreNotice {
		t.Errorf("memory index = %q, want %q", out, noMemoryStoreNotice)
	}
}

// configuredOuterProject makes a resolved Git project with a config and
// one unindexed project fact, and returns its root and its index path.
func configuredOuterProject(t *testing.T) (root, index string) {
	t.Helper()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	index = gitCheckoutWithFact(t, root)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	return root, index
}

func TestMemoryIndex_StopsAtTheCheckoutGitCannotReport(t *testing.T) {
	outer, outerIndex := configuredOuterProject(t)
	inner := filepath.Join(outer, "vendor", "lib")
	if err := os.MkdirAll(filepath.Join(inner, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", inner, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", inner)
	testutil.Chdir(t, filepath.Join(inner, "pkg"))

	out, err := runRoot(t, "memory", "index")

	if err != nil {
		t.Fatalf("memory index: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(outerIndex); err != nil || string(got) != "" {
		t.Errorf("the outer index changed to %q, err=%v", got, err)
	}
	if !strings.HasPrefix(out, "No memory store found in ") {
		t.Errorf("memory index = %q, want the no-store notice", out)
	}
}

func TestMemoryIndex_UsesTheNearestStoreAboveTheWorkingDirectory(t *testing.T) {
	outer, outerIndex := configuredOuterProject(t)
	lib := filepath.Join(outer, "packages", "lib")
	writeMemory(t, lib, ".agnostic-ai/memory", map[string]string{"lib.md": memoryFact("Lib", "project", "A lib fact")})
	if err := os.MkdirAll(filepath.Join(lib, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, filepath.Join(lib, "src"))

	out, err := runRoot(t, "memory", "index")

	if err != nil {
		t.Fatalf("memory index: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(lib, ".agnostic-ai", "memory", "MEMORY.md")); err != nil || string(got) != "- [Lib](lib.md): A lib fact\n" {
		t.Errorf("the nested store's index = %q, err=%v", got, err)
	}
	if got, err := os.ReadFile(outerIndex); err != nil || string(got) != "" {
		t.Errorf("the outer index changed to %q, err=%v", got, err)
	}
}

func TestMemory_PathImportAndListAgreeInANestedCheckout(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	outer, _ := configuredOuterProject(t)
	inner := filepath.Join(outer, "vendor", "lib")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", inner, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	source := t.TempDir()
	writeFile(t, filepath.Join(source, "MEMORY.md"), "- [Ext](ext.md): external\n")
	writeFile(t, filepath.Join(source, "ext.md"), memoryFact("Ext", "user", "external"))
	testutil.Chdir(t, inner)
	personal := filepath.Join(inner, ".agnostic-ai", "local", "memory")

	paths := memoryPaths(t)
	if out, err := runRoot(t, "memory", "import", "--path", source); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}
	list, err := runRoot(t, "memory", "list")

	if err != nil {
		t.Fatalf("memory list: %v\n%s", err, list)
	}
	if paths["personal"] != filepath.ToSlash(personal) {
		t.Errorf("memory path personal = %q, want %q", paths["personal"], filepath.ToSlash(personal))
	}
	if _, err := os.Stat(filepath.Join(personal, "ext.md")); err != nil {
		t.Errorf("import did not write the nested checkout's store: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outer, ".agnostic-ai", "local", "memory")); err == nil {
		t.Error("import wrote the outer project's personal store")
	}
	if !strings.Contains(list, "Ext") {
		t.Errorf("memory list does not show the imported fact:\n%s", list)
	}
}
