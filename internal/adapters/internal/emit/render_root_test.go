package emit

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestProjectAbs_KeepsRenderSessionsIndependent(t *testing.T) {
	root := t.TempDir()
	firstCopy, secondCopy := filepath.Join(root, "first-copy"), filepath.Join(root, "second-copy")
	firstProject, secondProject := filepath.Join(root, "first-project"), filepath.Join(root, "second-project")
	ordinary := NewSession(NewNotes(io.Discard))
	first := NewSession(NewNotes(io.Discard))
	second := NewSession(NewNotes(io.Discard))
	first.SetProjectFileAccess((projectfs.Access{}).WithRenderRoot(firstCopy, firstProject))
	second.SetProjectFileAccess(first.ProjectFileAccess().WithRenderRoot(secondCopy, secondProject))

	tests := []struct {
		name    string
		session *Session
		input   string
		want    string
	}{
		{"first copy", first, filepath.Join(firstCopy, "future", "output.md"), filepath.Join(firstProject, "future", "output.md")},
		{"second copy", second, filepath.Join(secondCopy, "future", "output.md"), filepath.Join(secondProject, "future", "output.md")},
		{"ordinary", ordinary, filepath.Join(firstCopy, "output.md"), filepath.Join(firstCopy, "output.md")},
		{"another preview", second, firstCopy, firstCopy},
		{"root itself", first, firstCopy, firstProject},
		{"sibling prefix", first, firstCopy + "-elsewhere", firstCopy + "-elsewhere"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkProjectAbs(t, tc.session, tc.input, tc.want)
		})
	}
}

func TestProjectAbs_PreservesLexicalAndResolvedSpellings(t *testing.T) {
	root := t.TempDir()
	copyRoot := filepath.Join(root, "copy")
	if err := os.Mkdir(copyRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	copyAlias := filepath.Join(root, "copy-alias")
	if err := os.Symlink(copyRoot, copyAlias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	insideAlias := filepath.Join(copyAlias, "inside-alias")
	if err := os.Symlink(copyRoot, insideAlias); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "project-spelling")
	sess := NewSession(NewNotes(io.Discard))
	sess.SetProjectFileAccess((projectfs.Access{}).WithRenderRoot(copyAlias, project))

	tail := filepath.Join("missing", "parent", "output.md")
	checkProjectAbs(t, sess, filepath.Join(copyRoot, tail), filepath.Join(project, tail))
	checkProjectAbs(t, sess, filepath.Join(insideAlias, tail), filepath.Join(project, "inside-alias", tail))

	sess.SetProjectFileAccess((projectfs.Access{}).WithRenderRoot(copyRoot, project))
	checkProjectAbs(t, sess, filepath.Join(copyAlias, tail), filepath.Join(project, tail))
}

func TestRewriteHookRoot_UsesThePreviewProjectsGitDirectory(t *testing.T) {
	worktree := t.TempDir()
	if err := os.Mkdir(filepath.Join(worktree, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	shadow := t.TempDir()
	testutil.Chdir(t, shadow)
	sess := NewSession(NewNotes(io.Discard))
	sess.SetProjectFileAccess((projectfs.Access{}).WithRenderRoot(shadow, filepath.Join(worktree, "nested")))
	command := `echo "${CLAUDE_PROJECT_DIR}/notes.md"`

	want := `echo "$(git rev-parse --show-toplevel)/nested/notes.md"`
	if got := sess.RewriteHookPath(command, "codex"); got != want {
		t.Errorf("POSIX hook = %q, want %q", got, want)
	}
	if got := sess.RewriteWindowsHookRoot(command, "codex"); got != want {
		t.Errorf("PowerShell hook = %q, want %q", got, want)
	}
	if got := NewSession(NewNotes(io.Discard)).RewriteHookPath(command, "codex"); strings.Contains(got, "/nested/") {
		t.Errorf("ordinary hook names the other project's folder: %q", got)
	}
	hook := spec.Entry{Kind: spec.KindHook, Name: "preview", Meta: map[string]any{
		"command":        command,
		"commandWindows": command,
	}}
	caps := Capabilities{Target: "codex", Supports: []spec.Kind{spec.KindHook}}
	bundle := spec.NewBundle([]spec.Entry{hook})
	if err := ReportUnsupported(caps, bundle, OnUnsupportedError, sess); err != nil {
		t.Errorf("preview refused an expandable hook: %v", err)
	}
}

func checkProjectAbs(t *testing.T, sess *Session, path, want string) {
	t.Helper()
	got, err := sess.ProjectAbs(path)
	if err != nil || got != want {
		t.Errorf("ProjectAbs(%q) = %q, %v, want %q", path, got, err, want)
	}
}
