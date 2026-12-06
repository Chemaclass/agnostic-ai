//go:build !windows

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The real run takes the project lock first and refuses a lock file it
// would write through a link or cannot lock. The preview copy holds a fresh lock file
// in a plain folder, so the preview checks the project's path (#4707).
func TestPreviews_RefuseALockPathAsTheRealRunDoes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func(t *testing.T, root string)
	}{
		{name: "lock file a link out of the project", build: func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# Notes\n")
			writeFile(t, filepath.Join(filepath.Dir(root), "out", "lk"), "")
			testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "out", "lk"), filepath.Join(root, ".agnostic-ai", projectLockName))
		}},
		{name: "lock path a folder", build: func(t *testing.T, root string) {
			t.Helper()
			mkdirAll(t, filepath.Join(root, ".agnostic-ai", projectLockName))
		}},
		{name: "lock path a pipe", build: func(t *testing.T, root string) {
			t.Helper()
			mkdirAll(t, filepath.Join(root, ".agnostic-ai"))
			if err := syscall.Mkfifo(filepath.Join(root, ".agnostic-ai", projectLockName), 0o600); err != nil {
				t.Skip(err)
			}
		}},
		{name: "spec folder a link to a folder that is not one", build: func(t *testing.T, root string) {
			t.Helper()
			outside := filepath.Join(filepath.Dir(root), "notspec")
			mkdirAll(t, outside)
			testutil.SymlinkOrSkip(t, outside, filepath.Join(root, ".agnostic-ai"))
		}},
	} {
		for _, run := range []struct {
			name    string
			args    []string
			project string
		}{
			{name: "import", args: []string{"import", "claude"}, project: "existing"},
			{name: "use", args: []string{"use", "claude"}, project: "existing"},
			{name: "use on a new project", args: []string{"use", "claude"}, project: "new"},
			{name: "use inside another project", args: []string{"use", "claude"}, project: "nested"},
			{name: "init --from", args: []string{"init", "--from", "claude", "--all"}, project: "new"},
			{name: "init --from on a project", args: []string{"init", "--from", "claude", "--all"}, project: "existing"},
		} {
			t.Run(tc.name+", "+run.name, func(t *testing.T) {
				var errs [2]error
				var outs [2]string
				userHome := t.TempDir()
				for i, args := range [][]string{append(slices.Clone(run.args), "--dry-run"), run.args} {
					useDryRunProject(t)
					// Both runs name the same user-level file in a refusal.
					t.Setenv("AGNOSTIC_AI_HOME", userHome)
					silence(t)
					isolateGit(t)
					root := filepath.Join(t.TempDir(), "project")
					gitInit(t, root)
					testutil.Chdir(t, root)
					switch run.project {
					case "existing":
						writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
					case "nested":
						writeFile(t, filepath.Join(filepath.Dir(root), "agnostic-ai.yaml"), "version: 1\ntargets: [gemini]\n")
					}
					writeFile(t, "AGENTS.md", "# Notes\n")
					writeFile(t, ".claude/rules/x.md", "Rule.\n")
					tc.build(t, root)
					lock := lockTarget(t, root)
					outs[i], errs[i] = useOutput(t, args...)
					if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
						errs[i] = note.err
					}
					if errs[i] != nil {
						errs[i] = errors.New(rootless(errs[i].Error(), filepath.Dir(root), filepath.Dir(root)))
					}
					if i == 0 && lockTarget(t, root) != lock {
						t.Errorf("the preview changed the lock file")
					}
				}
				if errs[1] == nil {
					t.Fatal("the real run passed the link")
				}
				if errs[0] == nil || errs[0].Error() != errs[1].Error() {
					t.Errorf("the preview ends with %v, the real run with %v", errs[0], errs[1])
				}
				// Every failed import preview ends with this count line.
				if strings.TrimSpace(strings.Replace(outs[0], "dry-run: 0 files would be written", "", 1)) != "" {
					t.Errorf("the preview printed before the refusal: %q", outs[0])
				}
			})
		}
	}
}

// lockTarget reads what the project's lock path holds, through links,
// without opening one that is not a file.
func lockTarget(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, ".agnostic-ai", projectLockName)
	info, err := os.Stat(path)
	if err != nil {
		return "missing"
	}
	if !info.Mode().IsRegular() {
		return info.Mode().String()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	return string(data)
}
