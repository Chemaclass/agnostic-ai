//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// A descriptor path names whatever the descriptor holds in each process:
// a regular file here can be the captured output in Git.
func TestGitTraceToFile_RefusesADescriptorPathThatHoldsARegularFile(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "stderr.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	fd := "/dev/fd/" + strconv.Itoa(int(f.Fd()))
	link := filepath.Join(t.TempDir(), "trace")
	if err := os.Symlink(fd, link); err != nil {
		t.Fatal(err)
	}
	devLink := filepath.Join(t.TempDir(), "dev")
	if err := os.Symlink("/dev", devLink); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{fd, "/dev/stderr", link, filepath.Join(devLink, "fd", strconv.Itoa(int(f.Fd()))), "/proc/self/fd/2"} {
		if gitTraceToFile(value) {
			t.Errorf("gitTraceToFile(%q) keeps a descriptor path", value)
		}
	}
	if !gitTraceToFile(f.Name()) {
		t.Errorf("gitTraceToFile(%q) drops a regular file", f.Name())
	}
}

func TestSourceGitEnv_ALowercaseTrace2KeyDoesNotTurnTheOverrideOff(t *testing.T) {
	file := filepath.Join(t.TempDir(), "trace")
	env, _ := sourceGitEnv([]string{"git_trace2=" + file})
	found := false
	for _, kv := range env {
		found = found || kv == "GIT_TRACE2=0"
	}
	if !found {
		t.Errorf("env = %v, want GIT_TRACE2=0, since Git reads only the exact key", env)
	}
}
