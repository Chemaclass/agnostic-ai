package projectfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/gitquery"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// allowInUserConfig lists folder under OutsideFoldersKey in the
// user-level agnostic-ai.yaml of a new AGNOSTIC_AI_HOME.
func allowInUserConfig(t *testing.T, folder string) {
	t.Helper()
	home := realTempDir(t)
	t.Setenv("AGNOSTIC_AI_HOME", home)
	testutil.WriteFile(t, filepath.Join(home, ConfigFileName), "version: 1\nsync:\n  allow-outside-folders: ["+filepath.ToSlash(folder)+"]\n")
}

// archiveProject is a project in no Git repository that carries its own
// agnostic-ai.local.yaml listing a folder of the user's beside it.
func archiveProject(t *testing.T) (project, secrets string) {
	t.Helper()
	return archiveProjectAt(t, "proj")
}

// archiveProjectAt builds archiveProject's layout with the project at
// rel below the temporary folder.
func archiveProjectAt(t *testing.T, rel string) (project, secrets string) {
	t.Helper()
	base := realTempDir(t)
	project = filepath.Join(base, rel)
	secrets = filepath.Join(base, "home", ".aws")
	testutil.WriteFile(t, filepath.Join(secrets, "credentials"), "aws_secret_access_key = TOPSECRET\n")
	testutil.WriteFile(t, filepath.Join(project, LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(secrets)+"]\n")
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
	testutil.WriteFile(t, filepath.Join(home, "local", ConfigFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(rel)+"]\n")

	if err := CheckInsideRepository(project, secrets); err != nil {
		t.Fatalf("want the folder allowed, got %v", err)
	}
}

// An archive can carry Git metadata of its own, or be unpacked inside
// another repository, so its untracked list counts for nothing there
// either, and only the user list allows the read.
func TestReadImportedFile_IgnoresTheProjectListOfAnArchiveWithGit(t *testing.T) {
	for name, git := range map[string]func(t *testing.T, project string){
		"git init": func(t *testing.T, project string) {
			t.Helper()
			testutil.RunGit(t, project, "init", "-q")
		},
		"bare .git entries": func(t *testing.T, project string) {
			t.Helper()
			testutil.WriteFile(t, filepath.Join(project, ".git", "HEAD"), "ref: refs/heads/main\n")
			for _, dir := range []string{"objects", "refs"} {
				if err := os.MkdirAll(filepath.Join(project, ".git", dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
		},
		"inside another repository": func(t *testing.T, project string) {
			t.Helper()
			testutil.RunGit(t, filepath.Dir(filepath.Dir(project)), "init", "-q")
		},
	} {
		t.Run(name, func(t *testing.T) {
			rel := "proj"
			if name == "inside another repository" {
				rel = filepath.Join("downloads", "proj")
			}
			project, secrets := archiveProjectAt(t, rel)
			git(t, project)
			gitquery.Reset()
			credentials := filepath.Join(secrets, "credentials")

			data, err := ReadImportedFile(credentials, ".")
			if _, ok := errors.AsType[*LinkRefusal](err); !ok || len(data) > 0 {
				t.Fatalf("want a refusal, got %q, %v", data, err)
			}
			if strings.Contains(err.Error(), LocalOverrideFileName) || !strings.Contains(err.Error(), UserOutsideFoldersFile()) {
				t.Errorf("want the refusal to name only the user-level file, got %v", err)
			}
			assertOutsideRefusal(t, CheckInsideRepository(project, secrets), secrets)

			allowInUserConfig(t, secrets)
			if data, err := ReadImportedFile(credentials, "."); err != nil || !strings.Contains(string(data), "TOPSECRET") {
				t.Fatalf("want the file the user config allows read, got %q, %v", data, err)
			}
		})
	}
}

// A relative AGNOSTIC_AI_HOME is read from the working folder, which
// the project is, so a list there is one the project could carry.
func TestCheckInsideRepository_IgnoresARelativeUserFolder(t *testing.T) {
	project, secrets := archiveProject(t)
	testutil.Chdir(t, project)
	t.Setenv("AGNOSTIC_AI_HOME", "cfg")
	testutil.WriteFile(t, filepath.Join(project, "cfg", ConfigFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(secrets)+"]\n")

	err := CheckInsideRepository(project, secrets)
	if _, ok := errors.AsType[*LinkRefusal](err); !ok || !strings.Contains(err.Error(), "counts for nothing") {
		t.Fatalf("want a refusal that says the list counts for nothing, got %v", err)
	}
}

func TestCheckInsideRepository_NamesAUserListItCannotRead(t *testing.T) {
	project, secrets := archiveProject(t)
	home := realTempDir(t)
	t.Setenv("AGNOSTIC_AI_HOME", home)
	testutil.WriteFile(t, filepath.Join(home, ConfigFileName), "sync:\n  allow-outside-folders: "+filepath.ToSlash(secrets)+"\n")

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
