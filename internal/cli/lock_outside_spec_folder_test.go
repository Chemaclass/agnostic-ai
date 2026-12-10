package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// linkedOutsideSpecFolder makes a Git project whose spec folder is a link
// (a junction on Windows) to a folder outside the repository, which no
// list allows.
func linkedOutsideSpecFolder(t *testing.T) (root, spec string) {
	t.Helper()
	isolateGit(t)
	withoutUserAllowList(t)
	root = testutil.TempCwd(t)
	silence(t)
	git(t, root, "init", "-q")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	spec = filepath.Join(t.TempDir(), "spec")
	writeFile(t, filepath.Join(spec, "AGNOSTIC_AI.md"), "Shared notes.\n")
	writeFile(t, filepath.Join(spec, "rules", "notes.md"), "Shared rule.\n")
	testutil.DirectoryAlias(t, spec, filepath.Join(root, config.SourceBaseDir))
	return root, spec
}

func assertNoLockIn(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, projectLockName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the run left %s in the outside folder: %v", projectLockName, err)
	}
}

// The lock lives in the spec folder, so a spec folder linked outside the
// repository is refused before the lock is written there (#4838), with
// the words the preview stops with.
func TestSync_LeavesAnOutsideSpecFolderAsItWas(t *testing.T) {
	_, spec := linkedOutsideSpecFolder(t)

	preview := runSync(t, "--gitignore=off", "--dry-run")
	err := runSync(t, "--gitignore=off")
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
		t.Fatalf("want the outside folder refusal, got %v", err)
	}
	if preview == nil || preview.Error() != err.Error() {
		t.Errorf("the preview ends with %v, the sync with %v", preview, err)
	}
	assertNoLockIn(t, spec)
}

func TestUse_LeavesAnOutsideSpecFolderAsItWas(t *testing.T) {
	root, spec := linkedOutsideSpecFolder(t)
	useDryRunProject(t)
	testutil.Chdir(t, root)

	_, preview := useOutput(t, "use", "codex", "--dry-run")
	_, err := useOutput(t, "use", "codex")
	if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
		t.Fatalf("want the outside folder refusal, got %v", err)
	}
	if preview == nil || preview.Error() != err.Error() {
		t.Errorf("the preview ends with %v, the run with %v", preview, err)
	}
	assertNoLockIn(t, spec)
}

// A spec folder the user-level config allows keeps the lock as before.
func TestSync_LocksAnOutsideSpecFolderTheUserConfigAllows(t *testing.T) {
	_, spec := linkedOutsideSpecFolder(t)
	allowInUserConfig(t, spec)

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with the spec folder allowed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(spec, projectLockName)); err != nil {
		t.Fatalf("the lock is not in the allowed spec folder: %v", err)
	}
}

func TestImport_LeavesAnOutsideSpecFolderAsItWas(t *testing.T) {
	root, spec := linkedOutsideSpecFolder(t)
	writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")

	_, preview := useOutput(t, "import", "claude", "--dry-run")
	_, err := useOutput(t, "import", "claude")
	if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
		t.Fatalf("want the outside folder refusal, got %v", err)
	}
	if preview == nil || preview.Error() != err.Error() {
		t.Errorf("the preview ends with %v, the run with %v", preview, err)
	}
	assertNoLockIn(t, spec)
}

// cleanup, revert, migrate and upgrade --requires lock the project
// before anything reads the spec folder, so a spec folder linked outside
// the repository is refused before the lock is written there, and a dry
// run stops with the same words (#4860).
func TestLockTakers_LeaveAnOutsideSpecFolderAsItWas(t *testing.T) {
	for name, c := range map[string]struct {
		args   []string
		dryRun bool
	}{
		"cleanup":            {args: []string{"cleanup"}, dryRun: true},
		"revert":             {args: []string{"revert"}, dryRun: true},
		"migrate":            {args: []string{"migrate"}, dryRun: true},
		"upgrade --requires": {args: []string{"upgrade", "--requires"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, spec := linkedOutsideSpecFolder(t)
			if name != "migrate" {
				// Without rules the specs load, so the run reaches the lock.
				if err := os.RemoveAll(filepath.Join(spec, "rules")); err != nil {
					t.Fatal(err)
				}
			}
			setRunningVersion(t, "1.0.0")

			_, err := useOutput(t, c.args...)
			if err == nil || !strings.Contains(err.Error(), "refusing to write into "+config.SourceBaseDir) {
				t.Fatalf("want the outside spec folder refusal, got %v", err)
			}
			if c.dryRun {
				_, preview := useOutput(t, append(c.args, "--dry-run")...)
				if preview == nil || preview.Error() != err.Error() {
					t.Errorf("the dry run ends with %v, the run with %v", preview, err)
				}
			}
			assertNoLockIn(t, spec)
		})
	}
}
