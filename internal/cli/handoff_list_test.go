package cli

import (
	"encoding/json"
	"maps"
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
