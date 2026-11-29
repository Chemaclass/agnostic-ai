package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// handoffSingleProject is a repository whose local folder Git ignores,
// with the working directory inside it.
func handoffSingleProject(t *testing.T) (root, branch, head string) {
	t.Helper()
	main := setupGitRepo(t)
	writeFile(t, filepath.Join(main, ".gitignore"), "/.agnostic-ai/local/\n")
	git(t, main, "add", ".gitignore")
	git(t, main, "commit", "-qm", "fixture")
	testutil.Chdir(t, main)
	return canonicalDir(main), git(t, main, "branch", "--show-current"), git(t, main, "rev-parse", "HEAD")
}

func TestHandoffList_RowsHoldShortCommitAndRelativePaths(t *testing.T) {
	root, branch, head := handoffSingleProject(t)
	writeListHandoff(t, filepath.Join(root, ".agnostic-ai", "local", "HANDOFF.md"), branch, root, head, "in progress", "-")
	out, err := runRoot(t, "handoff", "list")
	if err != nil {
		t.Fatalf("handoff list: %v %s", err, out)
	}
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, head) || strings.Contains(line, root) {
			t.Errorf("row holds the full commit ID or the absolute project path: %s", line)
		}
	}
	for _, want := range []string{head[:12], filepath.Join(".agnostic-ai", "local", "HANDOFF.md"), "in progress"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
}

func TestHandoffList_KeepsAHeadThatIsNotACommitID(t *testing.T) {
	root, branch, _ := handoffSingleProject(t)
	writeListHandoff(t, filepath.Join(root, ".agnostic-ai", "local", "HANDOFF.md"), branch, root, "see-the-release-tag", "ready", "-")
	out, err := runRoot(t, "handoff", "list")
	if err != nil || !strings.Contains(out, "see-the-release-tag") {
		t.Errorf("head text was cut: %v %s", err, out)
	}
}

func TestHandoffList_ShortensTheCommitOfADetachedTask(t *testing.T) {
	root, _, head := handoffSingleProject(t)
	git(t, root, "checkout", "--detach", "-q", "HEAD")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "local", "HANDOFF.auto.md"), "# Automatic handoff\ntool: codex | date: 2026-10-13T09:00Z | branch: detached | head: "+head+"\nworktree: "+root+" | detached: true\n")
	out, err := runRoot(t, "handoff", "list")
	if err != nil {
		t.Fatalf("handoff list: %v %s", err, out)
	}
	if !strings.Contains(out, "detached-"+head[:12]+" ") || strings.Contains(out, head) {
		t.Errorf("want the detached task named by 12 characters of its commit: %s", out)
	}
	for line := range strings.SplitSeq(out, "\n") {
		if len(line) > 120 {
			t.Errorf("row is %d characters wide: %s", len(line), line)
		}
	}
	out, err = runRoot(t, "handoff", "list", "--json")
	if err != nil || !strings.Contains(out, `"branch": "detached-`+head+`"`) {
		t.Errorf("JSON lost the full task name: %v %s", err, out)
	}
}

func TestHandoffList_ShortensTheCommitInADetachedNoteFileName(t *testing.T) {
	root, _, head := handoffSingleProject(t)
	git(t, root, "checkout", "--detach", "-q", "HEAD")
	file := filepath.Join(root, ".agnostic-ai", "local", "handoffs", "detached-"+head+".auto.md")
	writeFile(t, file, "# Automatic handoff\ntool: codex | date: 2026-10-13T09:00Z | branch: detached | head: "+head+"\nworktree: "+root+" | detached: true\n")
	out, err := runRoot(t, "handoff", "list")
	if err != nil {
		t.Fatalf("handoff list: %v %s", err, out)
	}
	if !strings.Contains(out, filepath.Join(".agnostic-ai", "local", "handoffs", "detached-"+head[:12]+".auto.md")) || strings.Contains(out, head) {
		t.Errorf("want the note file named by 12 characters of its commit: %s", out)
	}
	out, err = runRoot(t, "handoff", "list", "--json")
	if err != nil || !strings.Contains(out, "detached-"+head+".auto.md") {
		t.Errorf("JSON lost the full file name: %v %s", err, out)
	}
}

func TestHandoffList_JSONKeepsFullValues(t *testing.T) {
	root, branch, head := handoffSingleProject(t)
	if out, err := runRoot(t, "handoff", "list", "--json"); err != nil || strings.TrimSpace(out) != "[]" {
		t.Fatalf("empty list: %v %q", err, out)
	}
	file := filepath.Join(root, ".agnostic-ai", "local", "HANDOFF.md")
	writeListHandoff(t, file, branch, root, head, "in progress", "#9")
	out, err := runRoot(t, "handoff", "list", "--json")
	if err != nil {
		t.Fatalf("handoff list --json: %v %s", err, out)
	}
	var rows []map[string]string
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("not a JSON array of string fields: %v\n%s", err, out)
	}
	want := map[string]string{
		"branch": branch, "worktree": root, "head": head, "dirty": "clean",
		"date": "2026-10-13T09:00Z", "status": "in progress", "pr": "#9", "file": file,
	}
	if len(rows) != 1 || !maps.Equal(rows[0], want) {
		t.Errorf("rows = %v, want one row %v", rows, want)
	}
}

func TestHandoffList_HelpNamesTheNoteFilesAndColumnValues(t *testing.T) {
	out, err := runRoot(t, "handoff", "list", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".agnostic-ai/local/HANDOFF.md", "HANDOFF.auto.md", ".agnostic-ai/local/handoffs/*.md", "removed", "unknown", "--json", "agnostic-ai handoff list"} {
		if !strings.Contains(out, want) {
			t.Errorf("help misses %q:\n%s", want, out)
		}
	}
}

func TestHandoffList_GitCallsDoNotGrowWithNotes(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	store := filepath.Join(main, ".agnostic-ai", "local", "handoffs")
	run, calls := handoffGitRun, 0
	handoffGitRun = func(root, stdin string, args ...string) (string, error) {
		calls++
		return run(root, stdin, args...)
	}
	t.Cleanup(func() { handoffGitRun = run })
	count := func(notes int) int {
		t.Helper()
		for i := range notes {
			name := fmt.Sprintf("gone-%02d", i)
			writeListHandoff(t, filepath.Join(store, name+".md"), "gone/"+name, "/gone/"+name, head, "ready", "none")
		}
		calls = 0
		listed, err := listHandoffFiles(canonicalDir(main), handoffWorktrees(main))
		if err != nil || len(listed) != notes {
			t.Fatalf("listed %d notes, want %d: %v", len(listed), notes, err)
		}
		return calls
	}
	if few, many := count(2), count(20); few != many || many > 8 {
		t.Errorf("Git calls: %d for 2 notes, %d for 20 notes; want the same small number", few, many)
	}
}

func TestHandoffList_BatchedChecksSkipATrackedNote(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	store := filepath.Join(main, ".agnostic-ai", "local", "handoffs")
	writeListHandoff(t, filepath.Join(store, "kept.md"), "task/kept", main, head, "ready", "none")
	writeListHandoff(t, filepath.Join(store, "tracked.md"), "task/tracked", main, head, "ready", "none")
	git(t, main, "add", "-f", filepath.Join(store, "tracked.md"))
	out, err := runRoot(t, "handoff", "list")
	if err != nil {
		t.Fatalf("handoff list: %v %s", err, out)
	}
	if !strings.Contains(out, "task/kept") || strings.Contains(out, "task/tracked") {
		t.Errorf("want only the untracked note: %s", out)
	}
}

func TestHandoffList_SkipsANoteTrackedUnderAnotherSpellingOfItsFolder(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	writeListHandoff(t, filepath.Join(main, ".agnostic-ai", "local", "handoffs", "kept.md"), "task/kept", main, head, "ready", "none")
	writeListHandoff(t, filepath.Join(main, ".agnostic-ai", "local", "handoffs", "tracked.md"), "task/tracked", main, head, "ready", "none")
	writeListHandoff(t, filepath.Join(main, ".agnostic-ai", "local", "HANDOFF.md"), "task/legacy", main, head, "ready", "none")
	if _, err := os.Stat(filepath.Join(main, ".agnostic-ai", "LOCAL", "HANDOFF.md")); err != nil {
		t.Skip("the disk tells letter case apart")
	}
	git(t, main, "-c", "core.ignorecase=false", "add", "-f", ".agnostic-ai/LOCAL/handoffs/tracked.md", ".agnostic-ai/LOCAL/HANDOFF.md")
	check := func(mode string) {
		t.Helper()
		out, err := runRoot(t, "handoff", "list")
		if err != nil {
			t.Fatalf("%s: handoff list: %v %s", mode, err, out)
		}
		if !strings.Contains(out, "task/kept") || strings.Contains(out, "task/tracked") || strings.Contains(out, "task/legacy") {
			t.Errorf("%s: want only the untracked note: %s", mode, out)
		}
	}
	check("batched")
	run := handoffGitRun
	handoffGitRun = func(root, stdin string, args ...string) (string, error) {
		if stdin != "" {
			return "", errors.New("git check-ignore: batch refused")
		}
		return run(root, stdin, args...)
	}
	t.Cleanup(func() { handoffGitRun = run })
	check("one check per file")
}

func TestHandoffList_SkipsANoteReplacedAfterItWasChecked(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	store := filepath.Join(main, ".agnostic-ai", "local", "handoffs")
	writeListHandoff(t, filepath.Join(store, "kept.md"), "task/kept", main, head, "ready", "none")
	link := filepath.Join(store, "linked.md")
	writeListHandoff(t, link, "task/linked", main, head, "ready", "none")
	other := filepath.Join(t.TempDir(), "other.md")
	writeListHandoff(t, other, "task/other", main, head, "ready", "none")
	run, swapped := handoffGitRun, false
	handoffGitRun = func(root, stdin string, args ...string) (string, error) {
		out, err := run(root, stdin, args...)
		if args[0] == "ls-files" && !swapped {
			swapped = true
			if err := os.Remove(link); err != nil {
				t.Errorf("remove %s: %v", link, err)
			}
			if err := os.Symlink(other, link); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		}
		return out, err
	}
	t.Cleanup(func() { handoffGitRun = run })
	out, err := runRoot(t, "handoff", "list")
	if err != nil || !swapped {
		t.Fatalf("handoff list (swapped %v): %v %s", swapped, err, out)
	}
	if !strings.Contains(out, "task/kept") {
		t.Errorf("unchanged note lost: %s", out)
	}
	for _, gone := range []string{"task/other", "task/linked"} {
		if strings.Contains(out, gone) {
			t.Errorf("read a file that replaced a checked note (%s): %s", gone, out)
		}
	}
}

func TestHandoffList_TrackedListingIgnoresUnrelatedFiles(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	store := filepath.Join(main, ".agnostic-ai", "local", "handoffs")
	writeListHandoff(t, filepath.Join(store, "kept.md"), "task/kept", main, head, "ready", "none")
	writeListHandoff(t, filepath.Join(store, "tracked.md"), "task/tracked", main, head, "ready", "none")
	git(t, main, "add", "-f", filepath.Join(store, "tracked.md"))
	run, listed := handoffGitRun, 0
	handoffGitRun = func(root, stdin string, args ...string) (string, error) {
		out, err := run(root, stdin, args...)
		if args[0] == "ls-files" {
			listed += strings.Count(out, "\x00")
		}
		return out, err
	}
	t.Cleanup(func() { handoffGitRun = run })
	count := func() int {
		t.Helper()
		listed = 0
		if out, err := runRoot(t, "handoff", "list"); err != nil || !strings.Contains(out, "task/kept") || strings.Contains(out, "task/tracked") {
			t.Fatalf("handoff list: %v %s", err, out)
		}
		return listed
	}
	before := count()
	for i := range 30 {
		writeFile(t, filepath.Join(main, "src", "pkg", fmt.Sprintf("file-%02d.go", i)), "package pkg\n")
		writeFile(t, filepath.Join(main, "src", "pkg", "deep", fmt.Sprintf("file-%02d.go", i)), "package deep\n")
	}
	git(t, main, "add", "src")
	if after := count(); before != 1 || after != before {
		t.Errorf("Git listed %d tracked paths, then %d with an unrelated tree; want 1 both times", before, after)
	}
}

func TestHandoffList_FailsWhenGitCannotListTrackedFiles(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	writeListHandoff(t, filepath.Join(main, ".agnostic-ai", "local", "handoffs", "kept.md"), "task/kept", main, head, "ready", "none")
	run := handoffGitRun
	handoffGitRun = func(root, stdin string, args ...string) (string, error) {
		if args[0] == "ls-files" {
			return "", errors.New("git ls-files: index unreadable")
		}
		return run(root, stdin, args...)
	}
	t.Cleanup(func() { handoffGitRun = run })
	for _, args := range [][]string{{"handoff", "list"}, {"handoff", "list", "--json"}} {
		out, err := runRoot(t, args...)
		if err == nil || !strings.Contains(err.Error(), "index unreadable") || !strings.Contains(err.Error(), canonicalDir(main)) {
			t.Errorf("%v: want the Git error with the project path, got %v", args, err)
		}
		if strings.Contains(out, "[]") || strings.Contains(out, "No task handoffs") {
			t.Errorf("%v: reported an empty list: %s", args, out)
		}
	}
	if notes, err := readHandoffNotes(canonicalDir(main), handoffWorktrees(main), false); err != nil || len(notes) != 0 {
		t.Errorf("resume lookup: want no note and no error, got %v %v", notes, err)
	}
}

func TestHandoffList_ReportsNoHandoffOutsideGitWithANotePresent(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	writeListHandoff(t, filepath.Join(root, ".agnostic-ai", "local", "HANDOFF.md"), "main", root, "-", "ready", "none")
	out, err := runRoot(t, "handoff", "list")
	if err != nil || !strings.Contains(out, "No task handoffs") {
		t.Errorf("want the empty message outside Git: %v %s", err, out)
	}
}

func TestHandoffList_FallsBackToOneCheckPerFileWhenTheBatchFails(t *testing.T) {
	main, _, _ := handoffListProject(t)
	head := git(t, main, "rev-parse", "HEAD")
	writeListHandoff(t, filepath.Join(main, ".agnostic-ai", "local", "handoffs", "kept.md"), "task/kept", main, head, "ready", "none")
	run := handoffGitRun
	handoffGitRun = func(root, stdin string, args ...string) (string, error) {
		if stdin != "" {
			return "", errors.New("git check-ignore: batch refused")
		}
		return run(root, stdin, args...)
	}
	t.Cleanup(func() { handoffGitRun = run })
	out, err := runRoot(t, "handoff", "list")
	if err != nil || !strings.Contains(out, "task/kept") {
		t.Errorf("note lost when the batched check failed: %v %s", err, out)
	}
}
