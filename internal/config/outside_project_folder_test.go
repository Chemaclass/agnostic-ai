package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func assertUntrackedRefusal(t *testing.T, err error, data []byte, untracked string) {
	t.Helper()
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
		t.Fatalf("want a refusal, got %q, %v", data, err)
	}
	for _, want := range []string{"outside the project folder", "does not track " + untracked, OutsideFoldersKey, LocalOverrideFileName} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
}

// homeDotfilesProject is a project inside a home folder kept in Git that
// hides untracked files from git status, with a credentials file the
// repository does not track and does not ignore.
func homeDotfilesProject(t *testing.T) (home, project string) {
	t.Helper()
	home = realTempDir(t)
	project = filepath.Join(home, "code", "project")
	writeFile(t, filepath.Join(home, ".aws", "credentials"), "aws_secret_access_key = TOPSECRET\n")
	writeFile(t, filepath.Join(home, ".bashrc"), "alias ll='ls -l'\n")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, home, "init", "-q")
	gitRun(t, home, "config", "status.showUntrackedFiles", "no")
	gitRun(t, home, "add", ".bashrc")
	testutil.Chdir(t, project)
	return home, project
}

func TestReadImportedFile_RefusesAnUntrackedFileInTheHomeRepository(t *testing.T) {
	home, _ := homeDotfilesProject(t)
	creds := filepath.Join(home, ".aws", "credentials")

	data, err := ReadImportedFile(creds, ".")

	assertUntrackedRefusal(t, err, data, creds)
}

func TestReadImportedFile_ReadsAFileTheHomeRepositoryTracks(t *testing.T) {
	home, _ := homeDotfilesProject(t)

	data, err := ReadImportedFile(filepath.Join(home, ".bashrc"), ".")
	if err != nil || string(data) != "alias ll='ls -l'\n" {
		t.Fatalf("want the tracked file read, got %q, %v", data, err)
	}
}

func TestReadImportedFile_ReadsAnUntrackedFileTheLocalConfigAllows(t *testing.T) {
	home, project := homeDotfilesProject(t)
	writeFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(filepath.Join(home, ".aws"))+"]\n")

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
	writeFile(t, filepath.Join(shared, "CONVENTIONS.md"), "Shared.\n")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "add", "shared")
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
	writeFile(t, filepath.Join(shared, "notes.md"), "Draft.\n")

	data, err := ReadImportedFile(filepath.Join("..", "..", "shared", "notes.md"), ".")

	assertUntrackedRefusal(t, err, data, filepath.Join(shared, "notes.md"))
}

// A source folder outside the project folder loads only when its
// repository tracks every file in it.
func TestCheckInsideRepository_RefusesASiblingFolderWithAnUntrackedFile(t *testing.T) {
	_, _, shared := monorepoProject(t)
	writeFile(t, filepath.Join(shared, "notes.md"), "Draft.\n")

	err := CheckInsideRepository(".", shared)

	assertUntrackedRefusal(t, err, nil, filepath.Join(shared, "notes.md"))
}

func TestCheckInsideRepository_RefusesASiblingFolderWithAnIgnoredFile(t *testing.T) {
	repo, _, shared := monorepoProject(t)
	writeFile(t, filepath.Join(repo, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(shared, ".env"), "TOKEN=x\n")

	err := CheckInsideRepository(".", shared)

	assertUntrackedRefusal(t, err, nil, filepath.Join(shared, ".env"))
}

func TestCheckInsideRepository_StillReadsAnUntrackedFileInsideTheProjectFolder(t *testing.T) {
	_, project, _ := monorepoProject(t)
	writeFile(t, filepath.Join(project, "rules", "a.md"), "A.\n")

	if err := CheckInsideRepository(".", filepath.Join(project, "rules")); err != nil {
		t.Fatalf("want a folder inside the project allowed, got %v", err)
	}
}

// A submodule's files are its own repository's to track.
func TestReadImportedFile_ReadsAFileASubmoduleTracks(t *testing.T) {
	repo, _, _ := monorepoProject(t)
	lib := filepath.Join(realTempDir(t), "lib")
	writeFile(t, filepath.Join(lib, "RULES.md"), "Lib.\n")
	gitRun(t, lib, "init", "-q")
	gitRun(t, lib, "add", "RULES.md")
	gitRun(t, lib, "commit", "-qm", "lib")
	gitRun(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "vendor/lib")
	writeFile(t, filepath.Join(repo, "vendor", "lib", "draft.md"), "Draft.\n")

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
	writeFile(t, filepath.Join(nested, "RULES.md"), "Kit.\n")
	writeFile(t, filepath.Join(nested, "secret.txt"), "TOKEN=x\n")
	gitRun(t, nested, "init", "-q")
	gitRun(t, nested, "add", "RULES.md")

	data, err := ReadImportedFile(filepath.Join("..", "..", "tools", "kit", "RULES.md"), ".")
	if err != nil || string(data) != "Kit.\n" {
		t.Fatalf("want the nested repository's tracked file read, got %q, %v", data, err)
	}
	data, err = ReadImportedFile(filepath.Join("..", "..", "tools", "kit", "secret.txt"), ".")
	assertUntrackedRefusal(t, err, data, filepath.Join(nested, "secret.txt"))
}
