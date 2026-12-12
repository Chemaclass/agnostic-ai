package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const projectProbeTestLog = "AGNOSTIC_AI_PROJECT_PROBE_TEST_LOG"

func TestProject_ForwardedHooksCacheSuccessfulProbes(t *testing.T) {
	testutil.IsolateUserCache(t)
	root := budgetProject(t, "targets: [codex]\n")
	exe := "agnostic-ai"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	binDir := t.TempDir()
	path := filepath.Join(binDir, exe)
	writeProjectProbeTestBinary(t, path)
	allowProjectProbeTestBinary(t, path)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(root, "launches")
	t.Setenv(projectProbeTestLog, log)

	checkProjectProbeTestRun(t, log, "--version\nproject --help\nhook mailbox\n")
	checkProjectProbeTestRun(t, log, "hook mailbox\n")

	configPath := filepath.Join(root, "agnostic-ai.yaml")
	writeFile(t, configPath, "version: 1\nrequires: '0.83.0'\ntargets: [codex]\n")
	if _, err := runCLI(t, "project", "--", "hook", "mailbox"); err == nil ||
		!strings.Contains(err.Error(), "is 0.82.0, but requires 0.83.0; run `agnostic-ai project --bootstrap` (the lockfile must satisfy requires)") {
		t.Errorf("a warm binary must satisfy the current requires: %v", err)
	}
	launches, err := os.ReadFile(log)
	if !os.IsNotExist(err) {
		t.Errorf("a cached version mismatch must launch nothing: %q, %v", launches, err)
	}
	writeFile(t, configPath, "version: 1\ntargets: [codex]\n")
	stamp := time.Now().Add(-1 * time.Hour)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	checkProjectProbeTestRun(t, log, "--version\nproject --help\nhook mailbox\n")
	checkProjectProbeTestRun(t, log, "hook mailbox\n")
}

func TestProject_NPMProbeCacheTracksPlatformBinary(t *testing.T) {
	_, cpu := projectNodeExecutable()
	if cpu == "" {
		t.Skip("Native Node executable is unavailable on PATH")
	}
	// The npm probe deliberately skips caching when PATH contains a relative directory.
	dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool { return !filepath.IsAbs(dir) })
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	npm, err := filepath.Abs("../../npm")
	if err != nil {
		t.Fatal(err)
	}
	testutil.IsolateUserCache(t)
	for _, key := range []string{"AGNOSTIC_AI_BINARY", "NODE_OPTIONS", "NODE_PATH", "NODE_PRESERVE_SYMLINKS"} {
		t.Setenv(key, "")
	}
	root := budgetProject(t, "targets: [codex]\n")
	modules := filepath.Join(root, "node_modules")
	pkg := filepath.Join(modules, "agnostic-ai")
	for _, file := range []string{"package.json", "bin/agnostic-ai.js", "lib/platforms.js"} {
		data, err := os.ReadFile(filepath.Join(npm, file))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(pkg, file), string(data))
	}
	goos, exe := runtime.GOOS, "agnostic-ai"
	if goos == "windows" {
		goos, exe = "win32", "agnostic-ai.exe"
	} else {
		launcher := filepath.Join(pkg, "bin", "agnostic-ai.js")
		if err := os.Chmod(launcher, 0o755); err != nil {
			t.Fatal(err)
		}
		binDir := filepath.Join(modules, ".bin")
		if err := os.Mkdir(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(launcher, filepath.Join(binDir, "agnostic-ai")); err != nil {
			t.Fatal(err)
		}
	}
	platform := filepath.Join(modules, "@agnostic-ai", goos+"-"+cpu)
	path := filepath.Join(platform, exe)
	writeFile(t, filepath.Join(platform, "package.json"), "{}")
	writeProjectProbeTestBinary(t, path)
	allowProjectProbeTestBinary(t, path)
	log := filepath.Join(root, "launches")
	t.Setenv(projectProbeTestLog, log)

	checkProjectProbeTestRun(t, log, "--version\nproject --help\nhook mailbox\n")
	checkProjectProbeTestRun(t, log, "hook mailbox\n")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := path + ".tmp"
	writeProjectProbeTestBinary(t, changed)
	if err := os.Chtimes(changed, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(changed, path); err != nil {
		t.Fatal(err)
	}
	checkProjectProbeTestRun(t, log, "--version\nproject --help\nhook mailbox\n")
}

func TestProjectProbeCache_MissesOnUntrustedOrInvalidRecords(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission modes")
	}
	for _, tc := range []struct {
		name        string
		dir, file   os.FileMode
		link        bool
		record      string
		wantVersion string
	}{
		{"private", 0o700, 0o600, false, `{"stamp":"test","version":"0.82.0"}`, "0.82.0"},
		{"public directory", 0o777, 0o600, false, `{"stamp":"test","version":"0.82.0"}`, ""},
		{"public file", 0o700, 0o666, false, `{"stamp":"test","version":"0.82.0"}`, ""},
		{"symlink", 0o700, 0o600, true, `{"stamp":"test","version":"0.82.0"}`, ""},
		{"invalid JSON", 0o700, 0o600, false, `{"stamp":"test","version":"0.82.0"} extra`, ""},
		{"stale", 0o700, 0o600, false, `{"stamp":"earlier","version":"0.82.0"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache := projectProbeCache{dir: t.TempDir(), filename: "cache.json", stamp: "test"}
			if err := os.Chmod(cache.dir, tc.dir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(cache.dir, cache.filename)
			if tc.link {
				target := filepath.Join(cache.dir, "other")
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
				path = target
			}
			if err := os.WriteFile(path, []byte(tc.record), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.file); err != nil {
				t.Fatal(err)
			}
			if got := cache.readVersion(); got != tc.wantVersion {
				t.Errorf("read version %q, want %q", got, tc.wantVersion)
			}
		})
	}
}

func TestProjectProbeCache_RejectsCacheInsideRepository(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, "project", "nested")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary := projectBinary{path: self}
	testutil.IsolateUserCache(t)
	if cache := newProjectProbeCache(root, binary, self); cache.dir == "" {
		t.Fatal("expected to use the isolated cache")
	}
	home := filepath.Join(repo, "side-by-side")
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	if cache := newProjectProbeCache(root, binary, self); cache.dir != "" {
		t.Errorf("cache would write inside the repository: %s", cache.dir)
	}
}

func checkProjectProbeTestRun(t *testing.T, log, want string) {
	t.Helper()
	if out, err := runCLI(t, "project", "--", "hook", "mailbox"); err != nil {
		t.Fatalf("invoke project hook: %v\n%s", err, out)
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("child processes sent %q, want %q", got, want)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
}

func allowProjectProbeTestBinary(t *testing.T, path string) {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	previous := isProjectProbeCLI
	isProjectProbeCLI = func(f *os.File) bool { return f.Name() == real || previous(f) }
	t.Cleanup(func() { isProjectProbeCLI = previous })
}

func writeProjectProbeTestBinary(t *testing.T, destination string) {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(file, source)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
}

func runProjectProbeTestChild() (int, bool) {
	log := os.Getenv(projectProbeTestLog)
	args := strings.Join(os.Args[1:], " ")
	if log == "" || args != "--version" && args != "project --help" && args != "hook mailbox" {
		return 0, false
	}
	file, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1, true
	}
	_, err = fmt.Fprintln(file, args)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1, true
	}
	if args == "--version" {
		fmt.Println("agnostic-ai 0.82.0")
	}
	return 0, true
}
