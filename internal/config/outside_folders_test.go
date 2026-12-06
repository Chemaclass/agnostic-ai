package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// outsideRepo is a temp folder holding a Git repository with a project
// in its proj subfolder, a sibling folder of that repository, and a
// folder outside it.
func outsideRepo(t *testing.T) (project, sibling, outside string) {
	t.Helper()
	base := realTempDir(t)
	repo := filepath.Join(base, "repo")
	project = filepath.Join(repo, "proj")
	sibling = filepath.Join(repo, "shared")
	outside = filepath.Join(base, "outside")
	for _, dir := range []string{project, sibling, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}
	return project, sibling, outside
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func assertOutsideRefusal(t *testing.T, err error, names ...string) {
	t.Helper()
	if _, ok := errors.AsType[*LinkRefusal](err); !ok {
		t.Fatalf("want a refusal, got %v", err)
	}
	for _, want := range append(names, OutsideFoldersKey, LocalOverrideFileName) {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %s: %v", want, err)
		}
	}
}

func TestCheckInsideRepository_RefusesAFolderOutsideTheRepository(t *testing.T) {
	project, _, outside := outsideRepo(t)
	testutil.SymlinkOrSkip(t, outside, filepath.Join(project, ".agnostic-ai"))

	for _, path := range []string{
		filepath.Join(project, "..", "..", "outside"),
		outside,
		filepath.Join(project, ".agnostic-ai"),
	} {
		assertOutsideRefusal(t, CheckInsideRepository(project, path), path)
	}
}

func TestCheckInsideRepository_KeepsFoldersInsideTheRepository(t *testing.T) {
	project, sibling, _ := outsideRepo(t)
	testutil.SymlinkOrSkip(t, sibling, filepath.Join(project, ".agnostic-ai"))

	for _, path := range []string{
		project,
		filepath.Join(project, "..", "shared"),
		filepath.Join(project, ".agnostic-ai"),
		filepath.Join(project, "missing"),
		filepath.Join(project, "..", "..", "missing"),
	} {
		if err := CheckInsideRepository(project, path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestCheckInsideRepository_KeepsEveryFolderWithoutARepository(t *testing.T) {
	base := realTempDir(t)
	project := filepath.Join(base, "proj")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{project, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckInsideRepository(project, outside); err != nil {
		t.Fatal(err)
	}
}

func TestCheckInsideRepository_KeepsAFolderTheLocalConfigAllows(t *testing.T) {
	project, _, outside := outsideRepo(t)
	shared := filepath.Join(outside, "shared")
	if err := os.MkdirAll(filepath.Join(shared, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(outside, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLocal := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(project, LocalOverrideFileName), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for name, body := range map[string]string{
		"relative": "sync:\n  allow-outside-folders: [../../outside/shared]\n",
		"absolute": "sync:\n  allow-outside-folders: [" + shared + "]\n",
	} {
		t.Run(name, func(t *testing.T) {
			writeLocal(body)
			if err := CheckInsideRepository(project, filepath.Join(shared, "rules")); err != nil {
				t.Fatal(err)
			}
			assertOutsideRefusal(t, CheckInsideRepository(project, other), other)
		})
	}
}

// A repository can commit agnostic-ai.local.yaml, so a tracked one
// cannot allow a folder for the user.
func TestCheckInsideRepository_IgnoresATrackedLocalConfig(t *testing.T) {
	project, _, outside := outsideRepo(t)
	if err := os.WriteFile(filepath.Join(project, LocalOverrideFileName), []byte("sync:\n  allow-outside-folders: [../../outside]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", project, "add", LocalOverrideFileName).CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}

	err := CheckInsideRepository(project, outside)
	assertOutsideRefusal(t, err, outside)
	if !strings.Contains(err.Error(), "committed") {
		t.Errorf("the refusal does not say the local file is committed: %v", err)
	}
}

func TestLoad_RefusesOutsideFoldersInTheSharedConfig(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte("version: 1\nsync:\n  allow-outside-folders: [../x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(root)
	if err == nil || !strings.Contains(err.Error(), OutsideFoldersKey+" is personal") {
		t.Fatalf("want the key refused in the shared config, got %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, ConfigFileName), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, LocalOverrideFileName), []byte("sync:\n  allow-outside-folders: [../x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.WriteFile(filepath.Join(root, LocalOverrideFileName), []byte("sync:\n  allow-outside-folders: [~/specs]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "full path") {
			t.Fatalf("want a ~ entry refused, got %v", err)
		}
	}()
	if got := cfg.Sync.AllowOutsideFolders; len(got) != 1 || got[0] != "../x" {
		t.Fatalf("allow-outside-folders = %v", got)
	}
}

// Where Git runs but cannot name the top folder, as in a repository
// another user owns, a path outside the project is refused with Git's
// own message, which holds the remedy.
func TestCheckInsideRepository_RefusesWithGitsMessageWhenGitFails(t *testing.T) {
	project, sibling, _ := outsideRepo(t)
	// A runner's own config can trust every folder (safe.directory = *).
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	if exec.Command("git", "-C", project, "rev-parse", "--show-toplevel").Run() == nil {
		t.Skip("this Git does not refuse a repository another user owns")
	}
	gitquery.Reset()
	t.Cleanup(gitquery.Reset)

	err := CheckInsideRepository(project, sibling)
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "safe.directory") {
		t.Fatalf("want a refusal naming Git's remedy, got %v", err)
	}
	if err := CheckInsideRepository(project, filepath.Join(project, "missing-but-inside")); err != nil {
		t.Fatalf("a path inside the project needs no Git: %v", err)
	}
}

// In a preview the allowed folder may not exist yet, and the project the
// copy stands for may spell the folders above it another way than the
// copied source folder does, as Windows short names or letter case do:
// the list still allows the folder, as in the real run that creates it.
func TestCheckInsideRepository_AllowsAMissingFolderSpelledAnotherWayInAPreview(t *testing.T) {
	base := realTempDir(t)
	other := strings.ToUpper(base)
	if _, err := os.Stat(other); err != nil || other == base {
		t.Skip("the disk tells case apart")
	}
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", project, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}
	writeFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: [../shared]\n")
	copyRoot := filepath.Join(base, "preview", "project")
	copyShared := filepath.Join(base, "preview", "shared")
	for _, dir := range []string{copyRoot, filepath.Join(copyShared, "rules")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	defer CheckLinksInOriginals(map[string]string{
		copyRoot:   filepath.Join(other, "project"),
		copyShared: filepath.Join(base, "shared"),
	})()

	if err := CheckInsideRepository(copyRoot, filepath.Join(copyShared, "rules")); err != nil {
		t.Fatalf("want the allowed folder read in the preview, got %v", err)
	}
}

func TestIsWithin_MatchesAMissingFolderByTheFolderAboveIt(t *testing.T) {
	base := realTempDir(t)
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(base, alias); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if !isWithin(filepath.Join(alias, "missing"), filepath.Join(base, "missing", "rules")) {
		t.Errorf("a missing folder spelled through a link does not hold the path below it")
	}
	if isWithin(filepath.Join(alias, "missing"), filepath.Join(base, "missingness")) {
		t.Errorf("a sibling whose name starts the same counts as inside")
	}
}
