package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const (
	tabsFact = "---\nname: tabs\ndescription: user prefers tabs\nmetadata:\n  type: user\n---\n\nThe user prefers tabs.\n"
	ciFact   = "---\nname: ci-ubuntu\ndescription: CI runs on Ubuntu\nmetadata:\n  type: project\n---\n\nPR CI runs on Ubuntu.\n"
)

// importProject makes a Git project with the memory built-in and the
// claude target, and points Claude Code's config at a temp folder. It
// returns Claude's own memory store for the project, not yet created.
func importProject(t *testing.T) string {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_CODE_PROJECT_DIR_NAME", "")
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGNOSTIC_AI_HOME", home)
	testutil.TempCwd(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\nbuiltins: [memory]\n")
	silence(t)
	native, ok, err := adapters.NativeMemoryDir("claude", ".")
	if err != nil || !ok {
		t.Fatalf("NativeMemoryDir: %v %v", ok, err)
	}
	return native
}

func writeStore(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		writeFile(t, filepath.Join(dir, name), body)
	}
}

func listing(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s %s %d\n", e.Name(), info.ModTime(), info.Size())
	}
	return b.String()
}

var personalStore = filepath.Join(".agnostic-ai", "local", "memory")

func TestMemoryImport_CopiesClaudesFactsIntoPersonalMemory(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{
		"MEMORY.md":    "- [Tabs please](tabs.md) — the user prefers tabs\n",
		"tabs.md":      tabsFact,
		"ci-ubuntu.md": ciFact,
	})
	before := listing(t, native)

	out, err := runRoot(t, "memory", "import", "--from", "claude")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != tabsFact {
		t.Errorf("tabs.md = %q", got)
	}
	index := readFile(t, filepath.Join(personalStore, "MEMORY.md"))
	if !strings.Contains(index, "- [Tabs please](tabs.md) — the user prefers tabs\n") {
		t.Errorf("source index line not kept:\n%s", index)
	}
	if !strings.Contains(index, "- [ci-ubuntu](ci-ubuntu.md): CI runs on Ubuntu\n") {
		t.Errorf("unlinked fact got no line from its frontmatter:\n%s", index)
	}
	if !strings.Contains(out, "Copied 2 facts") {
		t.Errorf("output:\n%s", out)
	}
	if after := listing(t, native); after != before {
		t.Errorf("source changed:\nbefore %s\nafter %s", before, after)
	}
}

func TestMemoryImport_KeepsAFactPersonalMemoryAlreadyHas(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "ci-ubuntu.md": ciFact})
	writeStore(t, personalStore, map[string]string{
		"MEMORY.md":    "- [Tabs](tabs.md): mine\n",
		"tabs.md":      "my own tabs fact\n",
		"ci-ubuntu.md": ciFact,
	})

	out, err := runRoot(t, "memory", "import", "--from", "claude")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != "my own tabs fact\n" {
		t.Errorf("personal fact replaced: %q", got)
	}
	if !strings.Contains(out, "Kept 1 fact") || !strings.Contains(out, "  tabs.md") || strings.Contains(out, "ci-ubuntu.md") {
		t.Errorf("output:\n%s", out)
	}
	want := "- [Tabs](tabs.md): mine\n- [ci-ubuntu](ci-ubuntu.md): CI runs on Ubuntu\n"
	if got := readFile(t, filepath.Join(personalStore, "MEMORY.md")); got != want {
		t.Errorf("index = %q, want the unlinked identical fact added: %q", got, want)
	}
}

func TestMemoryImport_SkipsSymlinksAndSecrets(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{
		"token.md": "deploy with ghp_" + strings.Repeat("a", 36) + "\n",
		"tabs.md":  tabsFact,
	})
	outside := filepath.Join(t.TempDir(), "secret.md")
	writeFile(t, outside, "not a fact\n")
	if err := os.Symlink(outside, filepath.Join(native, "link.md")); err != nil {
		t.Skipf("symlink: %v", err)
	}

	out, err := runRoot(t, "memory", "import", "--from", "claude")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	for _, name := range []string{"token.md", "link.md"} {
		if _, err := os.Lstat(filepath.Join(personalStore, name)); err == nil {
			t.Errorf("%s copied", name)
		}
	}
	if !strings.Contains(out, "token.md: line 1 looks like a secret") || !strings.Contains(out, "link.md: not a regular file") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMemoryImport_DryRunWritesNothing(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if !strings.Contains(out, "Would copy 1 fact") {
		t.Errorf("output:\n%s", out)
	}
	if _, err := os.Stat(personalStore); err == nil {
		t.Error("dry run created the personal store")
	}
}

func TestMemoryImport_CopiesTheCheckoutStoreIntoTheRepoStore(t *testing.T) {
	importProject(t)
	writeFile(t, "agnostic-ai.local.yaml", "memory:\n  personal: repo\n")
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	out, err := runRoot(t, "memory", "import", "--from", "checkout")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	repo := memoryPaths(t)["personal"]
	if got := readFile(t, filepath.Join(filepath.FromSlash(repo), "tabs.md")); got != tabsFact {
		t.Errorf("repo store tabs.md = %q", got)
	}
}

func TestMemoryImport_RefusesToCopyAStoreIntoItself(t *testing.T) {
	importProject(t)
	writeStore(t, personalStore, map[string]string{"tabs.md": tabsFact})

	if out, err := runRoot(t, "memory", "import", "--from", "checkout"); err == nil || !strings.Contains(err.Error(), "personal memory store itself") {
		t.Errorf("err = %v\n%s", err, out)
	}
}

func TestMemoryImport_NeedsExactlyOneSource(t *testing.T) {
	importProject(t)

	for _, args := range [][]string{{"memory", "import"}, {"memory", "import", "--from", "claude", "--path", "x"}} {
		if _, err := runRoot(t, args...); err == nil || !strings.Contains(err.Error(), "one of --from or --path") {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestMemoryImport_SaysWhereItLookedForClaudesStore(t *testing.T) {
	native := importProject(t)

	_, err := runRoot(t, "memory", "import", "--from", "claude")

	if err == nil || !strings.Contains(err.Error(), filepath.ToSlash(native)) || !strings.Contains(err.Error(), "--path") {
		t.Errorf("err = %v", err)
	}
}

func TestMemoryImport_CopiesFromAnyFolderWithPath(t *testing.T) {
	importProject(t)
	other := filepath.Join(t.TempDir(), "gemini-memory")
	writeStore(t, other, map[string]string{"MEMORY.md": "- [CI](ci-ubuntu.md): CI\n", "ci-ubuntu.md": ciFact})

	if out, err := runRoot(t, "memory", "import", "--path", other); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "MEMORY.md")); got != "- [CI](ci-ubuntu.md): CI\n" {
		t.Errorf("index:\n%s", got)
	}
}

func TestSync_SeedsAnEmptyPersonalStoreFromClaudesOwnStore(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})
	before := listing(t, native)

	if err := runSync(t); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != tabsFact {
		t.Errorf("tabs.md = %q", got)
	}
	if after := listing(t, native); after != before {
		t.Errorf("source changed")
	}
}

func TestSync_DryRunSeedsNothing(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})

	if err := runSyncOnce(".", nil, true, false, "", 1); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(personalStore); err == nil {
		t.Error("dry run seeded the personal store")
	}
}

func TestSync_LeavesAPersonalStoreWithFactsAlone(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [CI](ci-ubuntu.md): CI\n", "ci-ubuntu.md": ciFact})

	if err := runSync(t); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(personalStore, "tabs.md")); err == nil {
		t.Error("sync merged into a personal store that holds facts")
	}
}

func TestLintMemory_ReportsClaudesFactsThatNoLongerLoad(t *testing.T) {
	native := importProject(t)
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "ci-ubuntu.md": ciFact})
	writeStore(t, personalStore, map[string]string{"ci-ubuntu.md": ciFact})

	out, err := runRoot(t, "memory", "lint")
	if err != nil && !strings.Contains(out, "LINT043") {
		t.Fatalf("memory lint: %v\n%s", err, out)
	}

	if !strings.Contains(out, "LINT043") || !strings.Contains(out, "1 fact here stopped loading") || !strings.Contains(out, "memory import --from claude") {
		t.Errorf("output:\n%s", out)
	}
}

func TestLintMemory_ClaudeFactsInEitherCheckoutArePresent(t *testing.T) {
	isolateGit(t)
	native := importProject(t)
	main, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	projectIndex := defaultMemoryStores[0].indexPath()
	writeFile(t, projectIndex, "# Project memory\n")
	git(t, main, "add", "agnostic-ai.yaml", filepath.ToSlash(projectIndex))
	git(t, main, "commit", "-qm", "memory fixture")
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}

	linked := filepath.Join(t.TempDir(), "linked")
	git(t, main, "worktree", "add", "-q", "--detach", linked)
	testutil.Chdir(t, linked)
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	if out, err := runRoot(t, "lint"); err != nil || strings.Contains(out, "LINT043") {
		t.Errorf("lint with the fact only in the main checkout: %v\n%s", err, out)
	}
	if _, err := os.Stat(personalStore); !os.IsNotExist(err) {
		t.Errorf("lint should leave the worktree store absent: %v", err)
	}

	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [CI](ci-ubuntu.md): CI\n", "ci-ubuntu.md": ciFact})
	writeStore(t, native, map[string]string{"ci-ubuntu.md": ciFact, "another-fact.md": tabsFact})
	out, _ := runRoot(t, "lint")
	if !strings.Contains(out, "LINT043") || !strings.Contains(out, "1 fact here stopped loading") || !strings.Contains(out, "memory import --from claude") {
		t.Errorf("lint with a fact missing from both checkouts:\n%s", out)
	}

	writeFile(t, "agnostic-ai.local.yaml", "memory:\n  personal: checkout\n")
	t.Run("main checkout switches to repo mode", func(t *testing.T) {
		testutil.Chdir(t, main)
		writeFile(t, "agnostic-ai.local.yaml", "memory:\n  personal: repo\n")
		if err := runSync(t); err != nil {
			t.Fatal(err)
		}
	})
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	out, err = runRoot(t, "lint")
	if err != nil || !strings.Contains(out, "LINT043") || !strings.Contains(out, "2 facts here stopped loading") {
		t.Errorf("lint with a stale fact in the main checkout store: %v\n%s", err, out)
	}
}

func TestLintMemory_ClaudeFactsUseTheSameProjectInTheMainCheckout(t *testing.T) {
	isolateGit(t)
	native := importProject(t)
	main, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join("apps", "client")
	configPath := filepath.Join(project, "agnostic-ai.yaml")
	projectIndex := filepath.Join(project, defaultMemoryStores[0].indexPath())
	writeFile(t, configPath, readFile(t, "agnostic-ai.yaml"))
	writeFile(t, projectIndex, "# Project memory\n")
	git(t, main, "add", filepath.ToSlash(configPath), filepath.ToSlash(projectIndex))
	git(t, main, "commit", "-qm", "nested memory fixture")
	writeStore(t, personalStore, map[string]string{"ci-ubuntu.md": ciFact})
	writeStore(t, filepath.Join(project, personalStore), map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	linked := filepath.Join(t.TempDir(), "linked")
	git(t, main, "worktree", "add", "-q", "--detach", linked)
	testutil.Chdir(t, filepath.Join(linked, project))
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	if out, err := runRoot(t, "lint"); err != nil || strings.Contains(out, "LINT043") {
		t.Errorf("lint with the fact in the same project in the main checkout: %v\n%s", err, out)
	}
	writeStore(t, native, map[string]string{"ci-ubuntu.md": ciFact})
	out, err := runRoot(t, "lint")
	if err != nil || !strings.Contains(out, "LINT043") || !strings.Contains(out, "1 fact here stopped loading") {
		t.Errorf("lint with a fact only at the main repository root: %v\n%s", err, out)
	}
}

func TestLintMemory_ReportsTheCheckoutStoreAfterSwitchingToRepoMode(t *testing.T) {
	importProject(t)
	writeFile(t, "agnostic-ai.local.yaml", "memory:\n  personal: repo\n")
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	out, _ := runRoot(t, "memory", "lint")

	if !strings.Contains(out, "LINT043") || !strings.Contains(out, "memory import --from checkout") {
		t.Errorf("output:\n%s", out)
	}
}

func TestLintMemory_StaysQuietWithoutAnotherStore(t *testing.T) {
	importProject(t)
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	out, _ := runRoot(t, "memory", "lint")

	if strings.Contains(out, "LINT043") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMemoryImport_KeepsTheCheckoutStoreOutOfGit(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})

	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if err := exec.Command("git", "check-ignore", "-q", filepath.Join(personalStore, "tabs.md")).Run(); err != nil {
		t.Errorf("personal store is not ignored after import: %v", err)
	}
}

func gitCommitAll(t *testing.T) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A", "-f", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestMemoryImport_RefusesAStoreGitTracks(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [CI](ci-ubuntu.md): CI\n", "ci-ubuntu.md": ciFact})
	gitCommitAll(t)

	_, err := runRoot(t, "memory", "import", "--from", "claude")

	if err == nil || !strings.Contains(err.Error(), "Git tracks") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(personalStore, "tabs.md")); err == nil {
		t.Error("import wrote into a tracked store")
	}
}

func TestMemoryImport_FinishesAnImportThatStoppedPartWay(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})
	writeStore(t, personalStore, map[string]string{"tabs.md": tabsFact})

	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "MEMORY.md")); got != "- [Tabs](tabs.md): tabs\n" {
		t.Errorf("index:\n%s", got)
	}
}

func TestMemoryImport_KeepsNotesFromTheSourceIndex(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{
		"MEMORY.md": "# Memory\n\n- [Tabs](tabs.md): tabs\nAlways run the tests before a push.\n",
		"tabs.md":   tabsFact,
	})

	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	notes := readFile(t, filepath.Join(personalStore, "claude-index-notes.md"))
	if !strings.Contains(notes, "# Memory\nAlways run the tests before a push.\n") || !strings.Contains(notes, "type: reference") {
		t.Errorf("notes fact:\n%s", notes)
	}
	if index := readFile(t, filepath.Join(personalStore, "MEMORY.md")); !strings.Contains(index, "(claude-index-notes.md)") {
		t.Errorf("index:\n%s", index)
	}
}

func TestMemoryImport_SkipsAnIndexWithOnlyHeadings(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "# Memory\n- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if _, err := os.Stat(filepath.Join(personalStore, "claude-index-notes.md")); err == nil {
		t.Error("headings alone became a notes fact")
	}
}

func TestLintMemory_CountsNotesInClaudesIndex(t *testing.T) {
	native := importProject(t)
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{"MEMORY.md": "Prefer small pull requests.\n"})
	writeStore(t, personalStore, map[string]string{"ci-ubuntu.md": ciFact})

	out, _ := runRoot(t, "memory", "lint")

	if !strings.Contains(out, "LINT043") || !strings.Contains(out, "1 fact here stopped loading") {
		t.Errorf("output:\n%s", out)
	}
}

func TestWriteNewFile_NeverReplacesAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.md")
	writeFile(t, path, "mine\n")

	created, err := writeNewFile(path, []byte("theirs\n"))

	if err != nil || created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	if got := readFile(t, path); got != "mine\n" {
		t.Errorf("file = %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("temporary file left behind: %v", entries)
	}
}

func TestLockMemoryStore_WaitsForTheImportHoldingIt(t *testing.T) {
	store := t.TempDir()
	unlock, err := lockMemoryStore(store)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(150 * time.Millisecond)
		close(released)
		unlock()
	}()

	second, err := lockMemoryStore(store)

	if err != nil {
		t.Fatal(err)
	}
	defer second()
	select {
	case <-released:
	default:
		t.Error("second lock taken while the first was held")
	}
}

func TestMemoryIndex_WaitsForImportBeforeReading(t *testing.T) {
	testutil.TempCwd(t)
	source := t.TempDir()
	const imported = "- [Tabs please](tabs.md): hand-written hook\n"
	writeStore(t, source, map[string]string{memoryIndexFile: imported, "tabs.md": tabsFact})
	writeStore(t, personalStore, map[string]string{memoryIndexFile: "# Personal memory\n", "ci.md": ciFact})
	plan, err := planMemoryImport(source, personalStore, "imported", memoryImportPick{})
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := lockMemoryStore(personalStore)
	if err != nil {
		t.Fatal(err)
	}
	importedResult := make(chan error, 1)
	go func() {
		defer unlock()
		time.Sleep(150 * time.Millisecond)
		importedResult <- plan.apply()
	}()

	out, err := runRoot(t, "memory", "index")
	if importErr := <-importedResult; importErr != nil {
		t.Fatalf("apply import: %v", importErr)
	}
	if err != nil {
		t.Fatalf("memory index: %v\n%s", err, out)
	}
	want := "# Personal memory\n" + imported + "- [ci-ubuntu](ci.md): CI runs on Ubuntu\n"
	if got := readFile(t, filepath.Join(personalStore, memoryIndexFile)); got != want {
		t.Errorf("index after import and rebuild = %q, want %q", got, want)
	}
}

func TestMemoryImport_BuildsAnIndexLineWhenTheSourceLineLooksLikeASecret(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{
		"MEMORY.md": "- [Deploy](tabs.md): deploy with ghp_" + strings.Repeat("a", 36) + "\n",
		"tabs.md":   tabsFact,
	})

	out, err := runRoot(t, "memory", "import", "--from", "claude")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	index := readFile(t, filepath.Join(personalStore, "MEMORY.md"))
	if strings.Contains(index, "ghp_") || !strings.Contains(index, "- [tabs](tabs.md): user prefers tabs\n") {
		t.Errorf("index:\n%s", index)
	}
	if !strings.Contains(out, "Built a new index line for 1 fact") {
		t.Errorf("output:\n%s", out)
	}
}

func TestLintMemory_ForgetsAFactTheUserDeletedAfterImport(t *testing.T) {
	native := importProject(t)
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "ci-ubuntu.md": ciFact})
	writeStore(t, personalStore, map[string]string{"MEMORY.md": ""})
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(personalStore, "tabs.md")); err != nil {
		t.Fatal(err)
	}

	out, _ := runRoot(t, "memory", "lint")

	if strings.Contains(out, "LINT043") {
		t.Errorf("a fact deleted after import still counts:\n%s", out)
	}
}

func TestSync_CheckSeedsNothing(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})

	_, _ = runRoot(t, "sync", "--check")

	if _, err := os.Stat(personalStore); err == nil {
		t.Error("sync --check seeded the personal store")
	}
}

func TestSync_NamesTheSeedCountAndSource(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "ci-ubuntu.md": ciFact})
	var notes strings.Builder
	adapters.SetWarner(&notes)
	t.Cleanup(func() { adapters.SetWarner(os.Stderr) })

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	if !strings.Contains(notes.String(), "claude: copied 2 facts from "+filepath.ToSlash(native)) {
		t.Errorf("notes:\n%s", notes.String())
	}
}

// repoStoreWithFacts writes facts into the repository store of the
// project in the working directory, then leaves repo mode.
func repoStoreWithFacts(t *testing.T, files map[string]string) {
	t.Helper()
	writeFile(t, "agnostic-ai.local.yaml", "memory:\n  personal: repo\n")
	repo := filepath.FromSlash(memoryPaths(t)["personal"])
	writeStore(t, repo, files)
	if err := os.Remove("agnostic-ai.local.yaml"); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryImport_CopiesTheRepoStoreIntoTheCheckout(t *testing.T) {
	importProject(t)
	repoStoreWithFacts(t, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	if out, err := runRoot(t, "memory", "import", "--from", "repo"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != tabsFact {
		t.Errorf("tabs.md = %q", got)
	}
}

func TestLintMemory_ReportsTheRepoStoreInCheckoutMode(t *testing.T) {
	importProject(t)
	repoStoreWithFacts(t, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	out, _ := runRoot(t, "memory", "lint")

	if !strings.Contains(out, "LINT043") || !strings.Contains(out, "memory import --from repo") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMemoryImport_NeverWritesThroughALinkedIndex(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})
	writeStore(t, personalStore, map[string]string{})
	if err := os.Symlink(filepath.Join(native, "MEMORY.md"), filepath.Join(personalStore, "MEMORY.md")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	before := readFile(t, filepath.Join(native, "MEMORY.md"))

	_, err := runRoot(t, "memory", "import", "--from", "claude")

	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("err = %v", err)
	}
	if after := readFile(t, filepath.Join(native, "MEMORY.md")); after != before {
		t.Errorf("source index changed:\n%s", after)
	}
}

func TestMemoryImport_IgnoresTheWholeStoreWhenOnlyMarkdownIsIgnored(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	writeFile(t, ".gitignore", "*.md\n")

	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	for _, name := range []string{".imported", ".declined", ".lock"} {
		if err := exec.Command("git", "check-ignore", "-q", filepath.Join(personalStore, name)).Run(); err != nil {
			t.Errorf("%s is not ignored: %v", name, err)
		}
	}
}

func TestLintMemory_StillCountsAFactImportCouldNotRead(t *testing.T) {
	native := importProject(t)
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "token.md": "deploy with ghp_" + strings.Repeat("a", 36) + "\n"})
	writeStore(t, personalStore, map[string]string{"MEMORY.md": ""})
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	out, _ := runRoot(t, "memory", "lint")

	if !strings.Contains(out, "LINT043") || !strings.Contains(out, "1 fact here stopped loading") {
		t.Errorf("the skipped fact should still count:\n%s", out)
	}
}

func TestMemoryImport_CopiesOnlyTheFactsYouPick(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "ci-ubuntu.md": ciFact})

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if _, err := os.Stat(filepath.Join(personalStore, "ci-ubuntu.md")); err == nil {
		t.Error("a fact outside --only was copied")
	}
	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != tabsFact {
		t.Errorf("tabs.md = %q", got)
	}
}

func TestMemoryImport_RejectsAnOnlyNameTheSourceLacks(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})

	_, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "nope.md")

	if err == nil || !strings.Contains(err.Error(), "--only nope.md") {
		t.Errorf("err = %v", err)
	}
	if errs.CodeOf(err) != errs.CodeFlagConflict {
		t.Errorf("a name the source lacks is a flag mistake: %v", err)
	}
}

// The notes fact comes from the source's MEMORY.md. When that index is
// there but cannot be read, --only or --skip naming the notes fact gets
// the read error, not a flag error saying the fact does not exist.
func TestMemoryImport_SelectingIndexNotesReportsAnUnreadableIndex(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file permission a non-root user cannot pass")
	}
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "Prefer small pull requests.\n", "tabs.md": tabsFact})
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "claude-index-notes.md", "--dry-run"); err != nil {
		t.Fatalf("selecting the notes fact of a readable index: %v\n%s", err, out)
	}
	index := filepath.Join(native, "MEMORY.md")
	if err := os.Chmod(index, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(index, 0o644) })

	for _, flag := range []string{"--only", "--skip"} {
		for _, name := range []string{"claude-index-notes.md", "claude-index-notes-2.md", "claude-index-notes-12.md"} {
			_, err := runRoot(t, "memory", "import", "--from", "claude", flag, name, "--dry-run")

			if err == nil || !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), index) {
				t.Errorf("%s %s: err = %v, want the read error naming %s", flag, name, err, index)
			}
			if got := errs.CodeOf(err); got != "" {
				t.Errorf("%s %s: code = %q, want none: %v", flag, name, got, err)
			}
		}
		// A name the notes fact can never take is a flag mistake, whether
		// or not the index reads.
		// Numbering starts at -2, so -1 is never the notes fact either.
		for _, name := range []string{"typo.md", "claude-index-notes-1.md"} {
			_, err := runRoot(t, "memory", "import", "--from", "claude", flag, name, "--dry-run")
			if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
				t.Errorf("%s %s: code = %q, want %s: %v", flag, name, got, errs.CodeFlagConflict, err)
			}
		}
	}
}

// An empty --only or --skip parses to no names at all, which would let
// every fact through; it is a flag mistake and copies nothing.
func TestMemoryImport_EmptySelectorIsAFlagErrorAndCopiesNothing(t *testing.T) {
	for _, flag := range []string{"--only", "--skip"} {
		t.Run(flag, func(t *testing.T) {
			importProject(t)
			other := filepath.Join(t.TempDir(), "facts")
			writeStore(t, other, map[string]string{"MEMORY.md": "- [CI](ci-ubuntu.md): CI\n", "ci-ubuntu.md": ciFact})

			_, err := runRoot(t, "memory", "import", "--path", other, flag, "")

			if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
				t.Errorf("code = %q, want %s: %v", got, errs.CodeFlagConflict, err)
			}
			if _, statErr := os.Stat(filepath.Join(personalStore, "ci-ubuntu.md")); !errors.Is(statErr, fs.ErrNotExist) {
				t.Errorf("an empty %s copied a fact: %v", flag, statErr)
			}
		})
	}
}

// A --path that is missing or names a file is a flag mistake; a folder
// that cannot be read keeps its cause and no code.
func TestMemoryImport_PathThatIsNoFolderIsAFlagError(t *testing.T) {
	importProject(t)
	file := filepath.Join(t.TempDir(), "agnostic-ai.yaml")
	writeFile(t, file, "version: 1\n")
	for _, path := range []string{file, filepath.Join(file, "child"), filepath.Join(t.TempDir(), "missing")} {
		_, err := runRoot(t, "memory", "import", "--path", path)
		if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
			t.Errorf("--path %s: code = %q, want %s: %v", path, got, errs.CodeFlagConflict, err)
		}
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	parent := t.TempDir()
	store := filepath.Join(parent, "store")
	writeStore(t, store, map[string]string{"tabs.md": tabsFact})
	if err := os.Chmod(parent, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	_, err := runRoot(t, "memory", "import", "--path", store)
	if !errors.Is(err, fs.ErrPermission) || errs.CodeOf(err) != "" {
		t.Errorf("--path behind a denied folder: err = %v, want the uncoded permission error", err)
	}
}

// Under --path the notes fact is imported-index-notes.md, so a notes name
// another source would use is a flag mistake even when the index cannot
// be read, while the notes name of this source reports the read error.
func TestMemoryImport_PathNotesNameOfAnotherSourceIsAFlagError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file permission a non-root user cannot pass")
	}
	importProject(t)
	other := filepath.Join(t.TempDir(), "gemini-memory")
	writeStore(t, other, map[string]string{"MEMORY.md": "Prefer small pull requests.\n", "tabs.md": tabsFact})
	index := filepath.Join(other, "MEMORY.md")
	if err := os.Chmod(index, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(index, 0o644) })

	for _, flag := range []string{"--only", "--skip"} {
		_, err := runRoot(t, "memory", "import", "--path", other, flag, "claude-index-notes.md", "--dry-run")
		if got := errs.CodeOf(err); got != errs.CodeFlagConflict {
			t.Errorf("%s claude-index-notes.md: code = %q, want %s: %v", flag, got, errs.CodeFlagConflict, err)
		}
		_, err = runRoot(t, "memory", "import", "--path", other, flag, "imported-index-notes-3.md", "--dry-run")
		if err == nil || !errors.Is(err, fs.ErrPermission) || errs.CodeOf(err) != "" {
			t.Errorf("%s imported-index-notes-3.md: err = %v, want the uncoded read error of %s", flag, err, index)
		}
	}
}

// A fact the source has but cannot be read is no flag mistake: --only
// names it rightly, and the read error says why it stopped.
func TestMemoryImport_OnlyAnUnreadableFactReportsTheReadError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file permission a non-root user cannot pass")
	}
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	locked := filepath.Join(native, "tabs.md")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })

	_, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md")

	if err == nil || !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), locked) {
		t.Errorf("err = %v, want the read error naming %s", err, locked)
	}
	if got := errs.CodeOf(err); got != "" {
		t.Errorf("code = %q, want none: %v", got, err)
	}
}

func TestMemoryImport_SaysEveryToolReadsWhatItCopies(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})

	dry, err := runRoot(t, "memory", "import", "--from", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, dry)
	}
	real, err := runRoot(t, "memory", "import", "--from", "claude")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, real)
	}

	if !strings.Contains(dry, "tabs.md: user prefers tabs") || !strings.Contains(dry, "Every tool reads personal memory. Check each fact above") {
		t.Errorf("dry run:\n%s", dry)
	}
	if !strings.Contains(real, "these facts now guide all of them") {
		t.Errorf("import:\n%s", real)
	}
}

func TestMemoryImport_KeepsIndexNotesWhenASourceFactUsesTheirName(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "Prefer small pull requests.\n", "claude-index-notes.md": tabsFact})
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(personalStore, "claude-index-notes.md")); got != tabsFact {
		t.Errorf("source fact = %q", got)
	}
	notes := readFile(t, filepath.Join(personalStore, "claude-index-notes-2.md"))
	if !strings.Contains(notes, "Prefer small pull requests.") {
		t.Errorf("notes = %q", notes)
	}
	before := listing(t, personalStore)
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("retry: %v\n%s", err, out)
	}
	if after := listing(t, personalStore); after != before {
		t.Errorf("retry changed store:\n%s\n%s", before, after)
	}
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(personalStore, "claude-index-notes-2.md")); err != nil {
		t.Fatal(err)
	}
	out, _ := runRoot(t, "memory", "lint")
	if strings.Contains(out, "LINT043") {
		t.Errorf("handled notes still reported:\n%s", out)
	}
}

func TestMemoryImport_GuardsTheDestinationOfASymlinkedStore(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	writeStore(t, "public-notes", map[string]string{"tracked.md": ciFact})
	if out, err := exec.Command("git", "add", "public-notes/tracked.md").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Dir(personalStore), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "public-notes"), personalStore); err != nil {
		t.Skipf("symlink: %v", err)
	}
	writeFile(t, ".gitignore", ".agnostic-ai/local/\n")
	_, err := runRoot(t, "memory", "import", "--from", "claude")
	if err == nil || !strings.Contains(err.Error(), "Git tracks") {
		t.Errorf("import error = %v", err)
	}
	if _, err := os.Stat(filepath.Join("public-notes", "tabs.md")); !os.IsNotExist(err) {
		t.Errorf("private fact reached tracked destination: %v", err)
	}
}

func TestMemoryImport_ExcludesTheDestinationOfASymlinkedParent(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact})
	if err := os.MkdirAll("public-notes", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".agnostic-ai", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "public-notes"), filepath.Join(".agnostic-ai", "local")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	writeFile(t, ".gitignore", ".agnostic-ai/local/\n")
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if err := exec.Command("git", "check-ignore", "-q", "public-notes/memory/tabs.md").Run(); err != nil {
		t.Errorf("effective destination is committable: %v", err)
	}
}

func TestMemoryImport_KeepsIndexNotesWhenTheDestinationUsesTheirName(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"MEMORY.md": "Prefer small pull requests.\n"})
	writeStore(t, personalStore, map[string]string{"claude-index-notes.md": tabsFact})
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(personalStore, "claude-index-notes.md")); got != tabsFact {
		t.Errorf("existing fact = %q", got)
	}
	if got := readFile(t, filepath.Join(personalStore, "claude-index-notes-2.md")); !strings.Contains(got, "Prefer small pull requests.") {
		t.Errorf("notes = %q", got)
	}
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil || !strings.Contains(out, "Nothing to copy") {
		t.Errorf("retry: %v\n%s", err, out)
	}
}

func TestMemoryImport_KeepsNewIndexNotesAfterTheCollidingSourceFactIsRemoved(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"claude-index-notes.md": tabsFact})
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("initial import: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(native, "claude-index-notes.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(native, "MEMORY.md"), "Prefer small pull requests.\n")
	if out, err := runRoot(t, "memory", "import", "--from", "claude"); err != nil {
		t.Fatalf("notes import: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(personalStore, "claude-index-notes.md")); got != tabsFact {
		t.Errorf("original fact = %q", got)
	}
	if got := readFile(t, filepath.Join(personalStore, "claude-index-notes-2.md")); !strings.Contains(got, "Prefer small pull requests.") {
		t.Errorf("new prose lost: %q", got)
	}
}

const oldFact = "---\nname: old\ndescription: an out of date fact\nmetadata:\n  type: project\n---\n\nCI runs on Travis.\n"

// claudeStoreToDecline syncs so Claude reads personal memory, then fills
// Claude's own store with three facts and an index with a prose note, so
// LINT043 counts four facts.
func claudeStoreToDecline(t *testing.T) string {
	t.Helper()
	native := importProject(t)
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	writeStore(t, native, map[string]string{
		"MEMORY.md":    "- [Tabs](tabs.md): tabs\nAlways run the tests before a push.\n",
		"tabs.md":      tabsFact,
		"ci-ubuntu.md": ciFact,
		"old.md":       oldFact,
	})
	return native
}

func lintOutput(t *testing.T) string {
	t.Helper()
	out, _ := runRoot(t, "memory", "lint")
	return out
}

func TestMemoryImport_SkipRecordsADeclineAndCopiesNothing(t *testing.T) {
	native := claudeStoreToDecline(t)
	before := listing(t, native)

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip", "old.md")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	for _, name := range []string{"tabs.md", "ci-ubuntu.md", "old.md"} {
		if _, err := os.Stat(filepath.Join(personalStore, name)); err == nil {
			t.Errorf("%s copied", name)
		}
	}
	record := readFile(t, filepath.Join(personalStore, ".declined"))
	if !strings.HasPrefix(record, "claude/old.md\tsha256:") || strings.Count(record, "\n") != 1 {
		t.Errorf(".declined = %q", record)
	}
	if info, err := os.Stat(filepath.Join(personalStore, ".declined")); err != nil {
		t.Errorf(".declined stat: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf(".declined mode: %v", info.Mode().Perm())
	}
	if !strings.Contains(out, "Declined 1 fact") || !strings.Contains(out, "  old.md") {
		t.Errorf("output:\n%s", out)
	}
	if after := listing(t, native); after != before {
		t.Errorf("source changed:\nbefore %s\nafter %s", before, after)
	}
}

func TestMemoryImport_SkipRestDeclinesEveryFactNotImported(t *testing.T) {
	native := claudeStoreToDecline(t)
	writeFile(t, filepath.Join(native, "token.md"), "deploy with ghp_"+strings.Repeat("a", 36)+"\n")
	writeStore(t, personalStore, map[string]string{"MEMORY.md": "- [Tabs](tabs.md): tabs\n", "tabs.md": tabsFact})

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip-rest")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	record := readFile(t, filepath.Join(personalStore, ".declined"))
	for _, key := range []string{"claude/ci-ubuntu.md\t", "claude/old.md\t", "claude/token.md\t", "claude/@index-notes/claude-index-notes.md\t"} {
		if !strings.Contains(record, key) {
			t.Errorf(".declined lacks %q:\n%s", key, record)
		}
	}
	if strings.Contains(record, "tabs.md") {
		t.Errorf("an imported fact was declined:\n%s", record)
	}
	if !strings.Contains(out, "Declined 4 facts") {
		t.Errorf("output:\n%s", out)
	}
	if lint := lintOutput(t); strings.Contains(lint, "LINT043") {
		t.Errorf("lint:\n%s", lint)
	}
}

func TestMemoryImport_OnlyWithSkipRestCopiesThePickAndDeclinesTheOthers(t *testing.T) {
	claudeStoreToDecline(t)

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md", "--skip-rest")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != tabsFact {
		t.Errorf("tabs.md = %q", got)
	}
	record := readFile(t, filepath.Join(personalStore, ".declined"))
	if strings.Contains(record, "tabs.md") || strings.Count(record, "\n") != 3 {
		t.Errorf(".declined:\n%s", record)
	}
	if !strings.Contains(out, "Copied 1 fact") || !strings.Contains(out, "Declined 3 facts") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMemoryImport_SkipRestAloneCopiesNothing(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip-rest")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	for _, name := range []string{"ci-ubuntu.md", "old.md", "claude-index-notes.md"} {
		if _, err := os.Stat(filepath.Join(personalStore, name)); err == nil {
			t.Errorf("%s copied", name)
		}
	}
	if !strings.Contains(out, "Declined 3 facts") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMemoryImport_RejectsASkipNameTheSourceLacks(t *testing.T) {
	claudeStoreToDecline(t)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--skip", "nope.md"}, "--skip nope.md"},
		{[]string{"--only", "old.md", "--skip", "old.md"}, "old.md"},
	} {
		args := append([]string{"memory", "import", "--from", "claude"}, tc.args...)
		if _, err := runRoot(t, args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: err = %v", tc.args, err)
		}
	}
	if _, err := os.Stat(filepath.Join(personalStore, ".declined")); err == nil {
		t.Error("a rejected run recorded a decline")
	}
}

func TestMemoryImport_DryRunShowsImportedDeclinedAndPending(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip-rest", "--dry-run"); err != nil || !strings.Contains(out, "Would decline 2 facts") {
		t.Fatalf("dry run with --skip-rest: %v\n%s", err, out)
	}
	recorded := readFile(t, filepath.Join(personalStore, ".declined"))

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}

	for _, want := range []string{
		"Would copy 2 facts", "  ci-ubuntu.md", "  claude-index-notes.md",
		"Already imported 1 fact:\n  tabs.md\n",
		"Left out 1 declined fact;", "  old.md\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run lacks %q:\n%s", want, out)
		}
	}
	if got := readFile(t, filepath.Join(personalStore, ".declined")); got != recorded {
		t.Errorf("dry run changed .declined:\n%s", got)
	}
}

func TestMemoryImport_LeavesDeclinedFactsOutOfAPlainImport(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	out, err := runRoot(t, "memory", "import", "--from", "claude")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if _, err := os.Stat(filepath.Join(personalStore, "old.md")); err == nil {
		t.Error("a declined fact was copied")
	}
	if !strings.Contains(out, "Copied 3 facts") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMemoryImport_OnlyBringsBackADeclinedFact(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "old.md")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, "old.md")); got != oldFact {
		t.Errorf("old.md = %q", got)
	}
}

func TestMemoryImport_SkipOnAnImportedFactRecordsNothing(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip", "tabs.md")
	if err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if _, err := os.Stat(filepath.Join(personalStore, ".declined")); err == nil {
		t.Error("an imported fact was declined")
	}
	if !strings.Contains(out, "already imported") || !strings.Contains(out, "  tabs.md") {
		t.Errorf("output:\n%s", out)
	}
}

func TestLintMemory_StaysQuietAfterImportingSomeAndDecliningTheOthers(t *testing.T) {
	native := claudeStoreToDecline(t)
	before := listing(t, native)
	if lint := lintOutput(t); !strings.Contains(lint, "4 facts here stopped loading") {
		t.Fatalf("lint before:\n%s", lint)
	}

	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}
	if lint := lintOutput(t); !strings.Contains(lint, "2 facts here stopped loading") {
		t.Errorf("lint after one decline:\n%s", lint)
	}
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip-rest"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if lint := lintOutput(t); strings.Contains(lint, "LINT043") {
		t.Errorf("lint after declining the rest:\n%s", lint)
	}
	if after := listing(t, native); after != before {
		t.Errorf("source changed:\nbefore %s\nafter %s", before, after)
	}
}

func TestLintMemory_SaysHowManyFactsWereDeclined(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	lint := lintOutput(t)

	if !strings.Contains(lint, "3 facts here stopped loading") || !strings.Contains(lint, "1 declined") {
		t.Errorf("lint:\n%s", lint)
	}
}

func TestLintMemory_CountsADeclinedFactThatChanged(t *testing.T) {
	native := claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip-rest"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}
	writeFile(t, filepath.Join(native, "old.md"), oldFact+"Now it runs on GitHub Actions.\n")

	lint := lintOutput(t)
	dry, err := runRoot(t, "memory", "import", "--from", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, dry)
	}

	if !strings.Contains(lint, "1 fact here stopped loading") {
		t.Errorf("lint:\n%s", lint)
	}
	if !strings.Contains(dry, "Would copy 1 fact") || !strings.Contains(dry, "old.md") || !strings.Contains(dry, "changed since declined") {
		t.Errorf("dry run:\n%s", dry)
	}
}

func TestMemoryImport_DeclinesFromCheckoutRepoAndPath(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) []string
		lints bool
	}{
		{"claude", func(t *testing.T) []string {
			t.Helper()
			claudeStoreToDecline(t)
			return []string{"--from", "claude"}
		}, true},
		{"checkout", func(t *testing.T) []string {
			t.Helper()
			importProject(t)
			writeFile(t, "agnostic-ai.local.yaml", "memory:\n  personal: repo\n")
			writeStore(t, personalStore, map[string]string{"tabs.md": tabsFact, "old.md": oldFact})
			return []string{"--from", "checkout"}
		}, true},
		{"repo", func(t *testing.T) []string {
			t.Helper()
			importProject(t)
			repoStoreWithFacts(t, map[string]string{"tabs.md": tabsFact, "old.md": oldFact})
			return []string{"--from", "repo"}
		}, true},
		{"path", func(t *testing.T) []string {
			t.Helper()
			importProject(t)
			other := filepath.Join(t.TempDir(), "gemini-memory")
			writeStore(t, other, map[string]string{"tabs.md": tabsFact, "old.md": oldFact})
			return []string{"--path", other}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.setup(t)

			args := append(append([]string{"memory", "import"}, source...), "--only", "tabs.md", "--skip-rest")
			out, err := runRoot(t, args...)
			if err != nil {
				t.Fatalf("memory import: %v\n%s", err, out)
			}

			if !strings.Contains(out, "Copied 1 fact") || !strings.Contains(out, "  old.md") {
				t.Errorf("output:\n%s", out)
			}
			if tc.lints {
				if lint := lintOutput(t); strings.Contains(lint, "LINT043") {
					t.Errorf("lint:\n%s", lint)
				}
			}
		})
	}
}

func TestSync_DoesNotSeedDeclinedFacts(t *testing.T) {
	native := importProject(t)
	writeStore(t, native, map[string]string{"tabs.md": tabsFact, "old.md": oldFact})
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if err := runSync(t); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(personalStore, "tabs.md")); got != tabsFact {
		t.Errorf("tabs.md = %q", got)
	}
	if _, err := os.Stat(filepath.Join(personalStore, "old.md")); err == nil {
		t.Error("sync seeded a declined fact")
	}
}

func TestMemoryImport_SaysNothingToCopyOnlyWhenNothingIsLeft(t *testing.T) {
	claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	for _, args := range [][]string{{"--only", "tabs.md", "--dry-run"}, {"--only", "tabs.md", "--skip-rest"}} {
		out, err := runRoot(t, append([]string{"memory", "import", "--from", "claude"}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if strings.Contains(out, "has every fact") {
			t.Errorf("%v claims every fact is there:\n%s", args, out)
		}
	}
}

func TestMemoryImport_DryRunWithOnlyListsThePendingFacts(t *testing.T) {
	claudeStoreToDecline(t)

	out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md", "--dry-run")
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}

	if !strings.Contains(out, "Pending 3 facts") || !strings.Contains(out, "  old.md\n") {
		t.Errorf("dry run:\n%s", out)
	}
}

func TestMemoryImport_StartsARecordOnItsOwnLine(t *testing.T) {
	claudeStoreToDecline(t)
	writeStore(t, personalStore, map[string]string{
		".declined": "claude/other.md",
		".imported": "claude/other.md",
	})

	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--only", "tabs.md", "--skip", "old.md"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if got := readFile(t, filepath.Join(personalStore, ".imported")); got != "claude/other.md\nclaude/tabs.md\n" {
		t.Errorf(".imported = %q", got)
	}
	declined := readFile(t, filepath.Join(personalStore, ".declined"))
	if !strings.HasPrefix(declined, "claude/other.md\nclaude/old.md\tsha256:") {
		t.Errorf(".declined = %q", declined)
	}
}

func TestMemoryImport_KeepsADeclineWhenOnlyLineEndingsChange(t *testing.T) {
	native := claudeStoreToDecline(t)
	if out, err := runRoot(t, "memory", "import", "--from", "claude", "--skip-rest"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}
	writeFile(t, filepath.Join(native, "old.md"), strings.ReplaceAll(oldFact, "\n", "\r\n"))

	if lint := lintOutput(t); strings.Contains(lint, "LINT043") {
		t.Errorf("lint:\n%s", lint)
	}
}

func TestValidateBuiltinMemory_AllowsAStoreWhoseFactsAreAllDeclined(t *testing.T) {
	importProject(t)
	repoStoreWithFacts(t, map[string]string{"old.md": oldFact})
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Targets: []string{"codex"}, Builtins: []string{"memory"}}
	if err := validateBuiltinMemory(root, cfg, nil); err == nil || !strings.Contains(err.Error(), "needs migration") {
		t.Fatalf("pending fact: err = %v", err)
	}
	if out, err := runRoot(t, "memory", "import", "--from", "repo", "--skip-rest"); err != nil {
		t.Fatalf("memory import: %v\n%s", err, out)
	}

	if err := validateBuiltinMemory(root, cfg, nil); err != nil {
		t.Errorf("declined fact still needs migration: %v", err)
	}
}

func TestMemoryImportPlan_DryRunWithNothingToCopyIsNotPastTense(t *testing.T) {
	plan := memoryImportPlan{source: "ext", target: "personal", declined: []string{"two.md"}, imported: []string{"ext.md"}}
	var dry, real bytes.Buffer

	plan.print(&dry, true)
	plan.print(&real, false)

	if strings.Contains(dry.String(), "copied") || !strings.HasPrefix(dry.String(), "Nothing to copy from ext.\n") {
		t.Errorf("dry run = %q", dry.String())
	}
	if !strings.HasPrefix(real.String(), "Nothing copied from ext.\n") {
		t.Errorf("real run = %q", real.String())
	}
}
