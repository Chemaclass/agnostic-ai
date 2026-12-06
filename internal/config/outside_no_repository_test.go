package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// allowInUserConfig lists folder under OutsideFoldersKey in the
// user-level agnostic-ai.yaml of a new AGNOSTIC_AI_HOME.
func allowInUserConfig(t *testing.T, folder string) string {
	t.Helper()
	home := realTempDir(t)
	t.Setenv("AGNOSTIC_AI_HOME", home)
	writeFile(t, filepath.Join(home, ConfigFileName), "version: 1\nsync:\n  allow-outside-folders: ["+filepath.ToSlash(folder)+"]\n")
	return home
}

// archiveProject is a project in no Git repository that carries its own
// agnostic-ai.local.yaml listing a folder of the user's beside it.
func archiveProject(t *testing.T) (project, secrets string) {
	t.Helper()
	base := realTempDir(t)
	project = filepath.Join(base, "proj")
	secrets = filepath.Join(base, "home", ".aws")
	writeFile(t, filepath.Join(secrets, "credentials"), "aws_secret_access_key = TOPSECRET\n")
	writeFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(secrets)+"]\n")
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Join(base, "user-source"))
	testutil.Chdir(t, project)
	return project, secrets
}

func assertUserRefusal(t *testing.T, err error, data []byte) {
	t.Helper()
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
		t.Fatalf("want a refusal, got %q, %v", data, err)
	}
	home, _ := UserSourceHome()
	for _, want := range []string{"in no Git repository", OutsideFoldersKey, filepath.Join(home, ConfigFileName)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), LocalOverrideFileName) {
		t.Errorf("the refusal names %s, which counts for nothing here: %v", LocalOverrideFileName, err)
	}
}

// Outside any repository the project's own list cannot allow a folder
// outside it, so an archive cannot hand sync the user's files (#4815).
func TestReadImportedFile_IgnoresTheProjectListOutsideAnyRepository(t *testing.T) {
	_, secrets := archiveProject(t)

	data, err := ReadImportedFile(filepath.Join(secrets, "credentials"), ".")

	assertUserRefusal(t, err, data)
}

func TestReadImportedFile_ReadsAFileTheUserConfigAllowsOutsideAnyRepository(t *testing.T) {
	_, secrets := archiveProject(t)
	allowInUserConfig(t, secrets)

	data, err := ReadImportedFile(filepath.Join(secrets, "credentials"), ".")
	if err != nil || !strings.Contains(string(data), "TOPSECRET") {
		t.Fatalf("want the file read, got %q, %v", data, err)
	}
}

func TestCheckInsideRepository_IgnoresTheProjectListOutsideAnyRepository(t *testing.T) {
	project, secrets := archiveProject(t)

	for _, check := range []func(string, string) error{CheckInsideRepository, CheckWriteInsideRepository} {
		assertUserRefusal(t, check(project, secrets), nil)
	}
}

func TestCheckInsideRepository_KeepsAFolderTheUserConfigAllowsOutsideAnyRepository(t *testing.T) {
	project, secrets := archiveProject(t)
	allowInUserConfig(t, filepath.Dir(secrets))

	for _, check := range []func(string, string) error{CheckInsideRepository, CheckWriteInsideRepository} {
		if err := check(project, secrets); err != nil {
			t.Errorf("want the folder allowed, got %v", err)
		}
	}
}

// The personal file under local/ counts as the user's too, and a
// relative entry is read from the user-level folder.
func TestCheckInsideRepository_ReadsTheUserLocalConfigAndRelativeEntries(t *testing.T) {
	project, secrets := archiveProject(t)
	home := realTempDir(t)
	t.Setenv("AGNOSTIC_AI_HOME", home)
	rel, err := filepath.Rel(home, secrets)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, "local", ConfigFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(rel)+"]\n")

	if err := CheckInsideRepository(project, secrets); err != nil {
		t.Fatalf("want the folder allowed, got %v", err)
	}
}

// A project inside a repository keeps its own list, and the user list
// does not widen it.
func TestCheckInsideRepository_KeepsTheProjectListInsideARepository(t *testing.T) {
	project, _, outside := outsideRepo(t)
	allowInUserConfig(t, outside)
	assertOutsideRefusal(t, CheckInsideRepository(project, outside), outside)

	writeFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(outside)+"]\n")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckInsideRepository(project, outside); err != nil {
		t.Fatalf("want the project list to count inside a repository, got %v", err)
	}
}

// A relative AGNOSTIC_AI_HOME is read from the working folder, which
// the project is, so a list there is one the project could carry.
func TestCheckInsideRepository_IgnoresARelativeUserFolder(t *testing.T) {
	project, secrets := archiveProject(t)
	testutil.Chdir(t, project)
	t.Setenv("AGNOSTIC_AI_HOME", "cfg")
	writeFile(t, filepath.Join(project, "cfg", ConfigFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(secrets)+"]\n")

	err := CheckInsideRepository(project, secrets)
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "counts for nothing") {
		t.Fatalf("want a refusal that says the list counts for nothing, got %v", err)
	}
}

func TestCheckInsideRepository_NamesAUserListItCannotRead(t *testing.T) {
	project, secrets := archiveProject(t)
	home := realTempDir(t)
	t.Setenv("AGNOSTIC_AI_HOME", home)
	writeFile(t, filepath.Join(home, ConfigFileName), "sync:\n  allow-outside-folders: "+filepath.ToSlash(secrets)+"\n")

	err := CheckInsideRepository(project, secrets)
	if err == nil || !strings.Contains(err.Error(), "sync cannot read") {
		t.Fatalf("want a refusal naming the unreadable list, got %v", err)
	}
}

func TestUserSourceHome_TakesHOMEBeforeTheSystemHomeFolder(t *testing.T) {
	home := realTempDir(t)
	t.Setenv("AGNOSTIC_AI_HOME", "")
	t.Setenv("HOME", home)

	got, err := UserSourceHome()
	if err != nil || got != filepath.Join(home, SourceBaseDir) {
		t.Fatalf("want %s, got %q, %v", filepath.Join(home, SourceBaseDir), got, err)
	}
}
