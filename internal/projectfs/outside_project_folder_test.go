package projectfs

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

func assertUntrackedRefusal(t *testing.T, err error, data []byte, untracked string) {
	t.Helper()
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
		t.Fatalf("want a refusal, got %q, %v", data, err)
	}
	for _, want := range []string{"outside the project folder", "does not track " + untracked, OutsideFoldersKey, UserOutsideFoldersFile()} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
}

// homeDotfilesProject is a project inside a home folder kept in Git that
// hides untracked files from git status, with a credentials file the
// repository does not track and does not ignore.
func homeDotfilesProject(t *testing.T) string {
	t.Helper()
	home := realTempDir(t)
	project := filepath.Join(home, "code", "project")
	testutil.WriteFile(t, filepath.Join(home, ".aws", "credentials"), "aws_secret_access_key = TOPSECRET\n")
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "alias ll='ls -l'\n")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, home, "init", "-q")
	testutil.RunGit(t, home, "config", "status.showUntrackedFiles", "no")
	testutil.RunGit(t, home, "add", ".bashrc")
	testutil.Chdir(t, project)
	return home
}

func TestReadImportedFile_RefusesAnUntrackedFileInTheHomeRepository(t *testing.T) {
	home := homeDotfilesProject(t)
	creds := filepath.Join(home, ".aws", "credentials")

	data, err := ReadImportedFile(creds, ".")

	assertUntrackedRefusal(t, err, data, creds)
}

func TestReadImportedFile_ReadsAFileTheHomeRepositoryTracks(t *testing.T) {
	home := homeDotfilesProject(t)

	data, err := ReadImportedFile(filepath.Join(home, ".bashrc"), ".")
	if err != nil || string(data) != "alias ll='ls -l'\n" {
		t.Fatalf("want the tracked file read, got %q, %v", data, err)
	}
}

func TestReadImportedFile_ReadsAnUntrackedFileTheUserConfigAllows(t *testing.T) {
	home := homeDotfilesProject(t)
	allowInUserConfig(t, filepath.Join(home, ".aws"))

	data, err := ReadImportedFile(filepath.Join(home, ".aws", "credentials"), ".")
	if err != nil || !strings.Contains(string(data), "TOPSECRET") {
		t.Fatalf("want the allowed file read, got %q, %v", data, err)
	}
}

// monorepoProject is a project in a subfolder of a repository, with a
// sibling folder beside it.
func monorepoProject(t *testing.T) (repo, project, shared string) {
	t.Helper()
	repo = realTempDir(t)
	project = filepath.Join(repo, "apps", "web")
	shared = filepath.Join(repo, "shared")
	testutil.WriteFile(t, filepath.Join(shared, "CONVENTIONS.md"), "Shared.\n")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, repo, "init", "-q")
	testutil.RunGit(t, repo, "add", "shared")
	testutil.Chdir(t, project)
	return repo, project, shared
}

func TestReadImportedFile_ReadsATrackedSiblingFile(t *testing.T) {
	_, _, shared := monorepoProject(t)

	data, err := ReadImportedFile(filepath.Join("..", "..", "shared", "CONVENTIONS.md"), ".")
	if err != nil || string(data) != "Shared.\n" {
		t.Fatalf("want the tracked sibling read, got %q, %v", data, err)
	}
	if err := CheckInsideRepository(".", shared); err != nil {
		t.Fatalf("want the tracked sibling folder allowed, got %v", err)
	}
}

func TestReadImportedFile_RefusesAnUntrackedSiblingFile(t *testing.T) {
	_, _, shared := monorepoProject(t)
	testutil.WriteFile(t, filepath.Join(shared, "notes.md"), "Draft.\n")

	data, err := ReadImportedFile(filepath.Join("..", "..", "shared", "notes.md"), ".")

	assertUntrackedRefusal(t, err, data, filepath.Join(shared, "notes.md"))
}

// A source folder outside the project folder loads only when its
// repository tracks every file in it.
func TestCheckInsideRepository_RefusesASiblingFolderWithAnUntrackedFile(t *testing.T) {
	_, _, shared := monorepoProject(t)
	testutil.WriteFile(t, filepath.Join(shared, "notes.md"), "Draft.\n")

	err := CheckInsideRepository(".", shared)

	assertUntrackedRefusal(t, err, nil, filepath.Join(shared, "notes.md"))
}

func TestCheckInsideRepository_RefusesASiblingFolderWithAnIgnoredFile(t *testing.T) {
	repo, _, shared := monorepoProject(t)
	testutil.WriteFile(t, filepath.Join(repo, ".gitignore"), ".env\n")
	testutil.WriteFile(t, filepath.Join(shared, ".env"), "TOKEN=x\n")

	err := CheckInsideRepository(".", shared)

	assertUntrackedRefusal(t, err, nil, filepath.Join(shared, ".env"))
}

func TestCheckInsideRepository_StillReadsAnUntrackedFileInsideTheProjectFolder(t *testing.T) {
	_, project, _ := monorepoProject(t)
	testutil.WriteFile(t, filepath.Join(project, "rules", "a.md"), "A.\n")

	if err := CheckInsideRepository(".", filepath.Join(project, "rules")); err != nil {
		t.Fatalf("want a folder inside the project allowed, got %v", err)
	}
}

// A submodule's files are its own repository's to track.
func TestReadImportedFile_ReadsAFileASubmoduleTracks(t *testing.T) {
	repo, _, _ := monorepoProject(t)
	lib := filepath.Join(realTempDir(t), "lib")
	testutil.WriteFile(t, filepath.Join(lib, "RULES.md"), "Lib.\n")
	testutil.RunGit(t, lib, "init", "-q")
	testutil.RunGit(t, lib, "add", "RULES.md")
	testutil.RunGit(t, lib, "commit", "-qm", "lib")
	testutil.RunGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "vendor/lib")
	testutil.WriteFile(t, filepath.Join(repo, "vendor", "lib", "draft.md"), "Draft.\n")

	data, err := ReadImportedFile(filepath.Join("..", "..", "vendor", "lib", "RULES.md"), ".")
	if err != nil || string(data) != "Lib.\n" {
		t.Fatalf("want the submodule's tracked file read, got %q, %v", data, err)
	}
	data, err = ReadImportedFile(filepath.Join("..", "..", "vendor", "lib", "draft.md"), ".")
	assertUntrackedRefusal(t, err, data, filepath.Join(repo, "vendor", "lib", "draft.md"))
}

// A repository cloned inside another is judged by its own index.
func TestReadImportedFile_JudgesANestedRepositoryByItsOwnIndex(t *testing.T) {
	repo, _, _ := monorepoProject(t)
	nested := filepath.Join(repo, "tools", "kit")
	testutil.WriteFile(t, filepath.Join(nested, "RULES.md"), "Kit.\n")
	testutil.WriteFile(t, filepath.Join(nested, "secret.txt"), "TOKEN=x\n")
	testutil.RunGit(t, nested, "init", "-q")
	testutil.RunGit(t, nested, "add", "RULES.md")

	data, err := ReadImportedFile(filepath.Join("..", "..", "tools", "kit", "RULES.md"), ".")
	if err != nil || string(data) != "Kit.\n" {
		t.Fatalf("want the nested repository's tracked file read, got %q, %v", data, err)
	}
	data, err = ReadImportedFile(filepath.Join("..", "..", "tools", "kit", "secret.txt"), ".")
	assertUntrackedRefusal(t, err, data, filepath.Join(nested, "secret.txt"))
}

func skipOnCaseSensitiveDisk(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(strings.ToUpper(dir)); err != nil {
		t.Skip("the disk tells letter case apart")
	}
}

// Git compares names as written, so a path spelled in another letter
// case is asked about the name the disk lists.
func TestReadImportedFile_RefusesAnUntrackedFileSpelledInAnotherCase(t *testing.T) {
	home := homeDotfilesProject(t)
	skipOnCaseSensitiveDisk(t, filepath.Join(home, ".aws"))

	for _, path := range []string{filepath.Join(home, ".aws", "CREDENTIALS"), filepath.Join(home, ".AWS", "Credentials")} {
		data, err := ReadImportedFile(path, ".")
		if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
			t.Errorf("%s: want a refusal, got %q, %v", path, data, err)
		}
	}
}

func TestCheckInsideRepository_RefusesAnUntrackedFolderSpelledInAnotherCase(t *testing.T) {
	repo, _, shared := monorepoProject(t)
	skipOnCaseSensitiveDisk(t, shared)
	testutil.WriteFile(t, filepath.Join(shared, "secret.md"), "SECRET\n")

	for _, path := range []string{filepath.Join(repo, "SHARED"), filepath.Join("..", "..", "SHARED")} {
		if err := CheckInsideRepository(".", path); err == nil {
			t.Errorf("%s: want a refusal", path)
		}
	}
}

func TestCheckInsideRepository_RefusesAFolderWithAnUntrackedFileInASubmodule(t *testing.T) {
	repo, _, shared := monorepoProject(t)
	lib := filepath.Join(realTempDir(t), "lib")
	testutil.WriteFile(t, filepath.Join(lib, "a.md"), "a\n")
	testutil.RunGit(t, lib, "init", "-q")
	testutil.RunGit(t, lib, "add", "a.md")
	testutil.RunGit(t, lib, "commit", "-qm", "lib")
	testutil.RunGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "shared/lib")
	if err := CheckInsideRepository(".", shared); err != nil {
		t.Fatalf("want a fully tracked submodule allowed, got %v", err)
	}
	testutil.WriteFile(t, filepath.Join(shared, "lib", "secret.md"), "SECRET\n")
	gitquery.Reset()

	assertUntrackedRefusal(t, CheckInsideRepository(".", shared), nil, filepath.Join(shared, "lib", "secret.md"))
}

func TestCheckInsideRepository_RefusesFilesBelowASubmoduleEntryWithoutARepository(t *testing.T) {
	repo, _, shared := monorepoProject(t)
	testutil.RunGit(t, repo, "commit", "-qm", "init")
	head, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	testutil.RunGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+strings.TrimSpace(string(head))+",shared/lib")
	testutil.WriteFile(t, filepath.Join(shared, "lib", "secret.md"), "SECRET\n")

	assertUntrackedRefusal(t, CheckInsideRepository(".", shared), nil, filepath.Join(shared, "lib"))
	if err := CheckInsideRepository(".", filepath.Join(shared, "lib")); err == nil {
		t.Errorf("want the folder below the entry refused")
	}
}

func TestCheckInsideRepository_JudgesANestedRepositoryInAFolderByItsOwnIndex(t *testing.T) {
	_, _, shared := monorepoProject(t)
	nested := filepath.Join(shared, "kit")
	testutil.WriteFile(t, filepath.Join(nested, "RULES.md"), "Kit.\n")
	testutil.RunGit(t, nested, "init", "-q")
	testutil.RunGit(t, nested, "add", "RULES.md")
	if err := CheckInsideRepository(".", shared); err != nil {
		t.Fatalf("want a fully tracked nested repository allowed, got %v", err)
	}
	testutil.WriteFile(t, filepath.Join(nested, "secret.txt"), "TOKEN=x\n")
	gitquery.Reset()

	assertUntrackedRefusal(t, CheckInsideRepository(".", shared), nil, filepath.Join(nested, "secret.txt"))
}

// The personal folder of a linked spec folder is checked when its own
// layer loads, not as part of the spec folder.
func TestCheckInsideRepository_LeavesTheLinkedPersonalFolderToItsLayer(t *testing.T) {
	repo, project, shared := monorepoProject(t)
	specs := filepath.Join(shared, SourceBaseDir)
	testutil.WriteFile(t, filepath.Join(specs, "rules", "r.md"), "R.\n")
	testutil.WriteFile(t, filepath.Join(repo, ".gitignore"), "local/\n")
	testutil.RunGit(t, repo, "add", ".")
	testutil.WriteFile(t, filepath.Join(specs, "local", "rules", "mine.md"), "Mine.\n")
	testutil.SymlinkOrSkip(t, specs, filepath.Join(project, SourceBaseDir))

	if err := CheckInsideRepository(".", filepath.Join(project, SourceBaseDir)); err != nil {
		t.Fatalf("want the spec folder allowed, got %v", err)
	}
	if err := CheckInsideRepository(".", filepath.Join(project, SourceBaseDir, "local", "rules")); err == nil {
		t.Errorf("want the untracked personal rules refused")
	}
}

// A folder a preview plans holds files the run leaves untracked, so the
// preview ends as the run does.
func TestCheckInsideRepository_RefusesAFolderAPreviewPlansOutsideTheProject(t *testing.T) {
	repo, project, shared := monorepoProject(t)
	specs := filepath.Join(shared, SourceBaseDir)
	testutil.WriteFile(t, filepath.Join(specs, "agents", "a.md"), "A.\n")
	testutil.RunGit(t, repo, "add", ".")
	testutil.SymlinkOrSkip(t, specs, filepath.Join(project, SourceBaseDir))
	copied := realTempDir(t)
	testutil.WriteFile(t, filepath.Join(copied, SourceBaseDir, "rules", "r.md"), "R.\n")
	access := (Access{}).WithPreviewCopies(map[string]string{copied: project})

	err := access.CheckInsideRepository(copied, filepath.Join(copied, SourceBaseDir, "rules"))
	if err == nil || !strings.Contains(err.Error(), "does not track") {
		t.Fatalf("want the planned folder refused as untracked, got %v", err)
	}
}

func TestCheckInsideRepository_FindsANestedRepositoryBelowAnUntrackedFolder(t *testing.T) {
	_, _, shared := monorepoProject(t)
	nested := filepath.Join(shared, "a", "kit")
	testutil.WriteFile(t, filepath.Join(nested, "RULES.md"), "Kit.\n")
	testutil.RunGit(t, nested, "init", "-q")
	testutil.RunGit(t, nested, "add", "RULES.md")
	if err := CheckInsideRepository(".", shared); err != nil {
		t.Fatalf("want a fully tracked nested repository allowed, got %v", err)
	}
	testutil.WriteFile(t, filepath.Join(shared, "a", "loose.md"), "Loose.\n")
	gitquery.Reset()

	assertUntrackedRefusal(t, CheckInsideRepository(".", shared), nil, filepath.Join(shared, "a", "loose.md"))
}
