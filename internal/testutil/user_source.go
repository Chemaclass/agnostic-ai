package testutil

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// IsolateUserSource points AGNOSTIC_AI_HOME at a new empty folder for the
// whole test process, so no test reads the user-level config of the
// machine running it. Call it once from TestMain; the returned function
// removes the folder.
func IsolateUserSource() (func(), error) {
	dir, err := os.MkdirTemp("", "agnostic-user-source-")
	if err != nil {
		return nil, err
	}
	if err := os.Setenv("AGNOSTIC_AI_HOME", dir); err != nil {
		return nil, err
	}
	return func() { _ = os.RemoveAll(dir) }, nil
}

// AllowInUserConfig points AGNOSTIC_AI_HOME at a new folder whose
// agnostic-ai.yaml lists folders under sync.allow-outside-folders, the
// only list a project in no Git repository reads.
func AllowInUserConfig(t *testing.T, folders ...string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", home)
	var list strings.Builder
	for _, folder := range folders {
		list.WriteString("\n    - " + strconv.Quote(filepath.ToSlash(folder)))
	}
	WriteFile(t, filepath.Join(home, "agnostic-ai.yaml"), "version: 1\nsync:\n  allow-outside-folders:"+list.String()+"\n")
}

// TrustTempFolderInUserConfig lists the system temp folder in the local
// config of the user-level folder under home, so a test project with no
// Git repository may read a folder beside it, as test projects did
// before only the user-level list counted there. A test of that rule
// sets its own AGNOSTIC_AI_HOME.
func TrustTempFolderInUserConfig(home string) error {
	local := filepath.Join(home, ".agnostic-ai", "local")
	if err := os.MkdirAll(local, 0o755); err != nil {
		return err
	}
	entry := strconv.Quote(filepath.ToSlash(os.TempDir()))
	return os.WriteFile(filepath.Join(local, "agnostic-ai.yaml"), []byte("sync:\n  allow-outside-folders: ["+entry+"]\n"), 0o644)
}
