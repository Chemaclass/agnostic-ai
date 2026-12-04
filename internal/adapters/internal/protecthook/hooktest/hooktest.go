// Package hooktest runs a generated protect hook under every sh and awk
// the machine has, for the adapter tests that feed it real payloads.
package hooktest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/hookrun"
)

// Result is one hook run's exit code and output.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Runtime is one shell plus the PATH that picks its awk, and any other
// environment the run adds.
type Runtime struct {
	Name, Sh, Path string
	Env            []string
}

// Runtimes lists sh and dash, each with the system awk and with every
// other awk on PATH (mawk, gawk, busybox), so the script runs as macOS
// and Debian ship it.
func Runtimes(t *testing.T) []Runtime {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the generated hook needs a POSIX shell")
	}
	paths := map[string]string{"awk": "/usr/bin:/bin"}
	for _, name := range []string{"mawk", "gawk", "busybox"} {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		dir := t.TempDir()
		link := filepath.Join(dir, "awk")
		if name == "busybox" {
			if err := os.WriteFile(link, []byte("#!/bin/sh\nexec "+bin+" awk \"$@\"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Symlink(bin, link); err != nil {
			t.Fatal(err)
		}
		paths[name] = dir + ":/usr/bin:/bin"
	}
	var out []Runtime
	for _, shell := range []string{"sh", "dash"} {
		sh, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		for awk, path := range paths {
			out = append(out, Runtime{Name: shell + "+" + awk, Sh: sh, Path: path})
		}
	}
	if len(out) == 0 {
		t.Skip("no sh on PATH")
	}
	slices.SortFunc(out, func(a, b Runtime) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// cpuNanos adds up the processor time of every hook run so far.
var cpuNanos atomic.Int64

// CPUTime is the processor time the hook runs of this test binary have
// used so far, the shells and the commands they waited for. A test that
// bounds how long a hook takes compares two readings: unlike the clock,
// they do not grow when the machine is busy with other work.
func CPUTime() time.Duration { return time.Duration(cpuNanos.Load()) }

// RunAll runs script from dir with payload on stdin under every
// runtime and fails the test when they disagree.
func RunAll(t *testing.T, script, dir string, payload []byte, env ...string) Result {
	t.Helper()
	runtimes := Runtimes(t)
	for i := range runtimes {
		runtimes[i].Env = append(runtimes[i].Env, env...)
	}
	first := Run(t, runtimes[0], script, dir, payload)
	for _, rt := range runtimes[1:] {
		if got := Run(t, rt, script, dir, payload); got != first {
			t.Errorf("%s: %+v, but %s: %+v", rt.Name, got, runtimes[0].Name, first)
		}
	}
	return first
}

// RunWindowsSeparators uses Git Bash on Windows and exercises the same
// separator rules under the available shells on other systems.
func RunWindowsSeparators(t *testing.T, script, dir string, input []byte) Result {
	t.Helper()
	if runtime.GOOS != "windows" {
		return RunAll(t, script, dir, input, "OSTYPE=msys")
	}

	bash := hookrun.Argv("claude", runtime.GOOS, hookrun.Handler{Shell: "bash"})[0]
	if !filepath.IsAbs(bash) || !strings.EqualFold(filepath.Base(bash), "bash.exe") {
		const message = "native separator tests require Git for Windows Bash"
		if os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatal(message)
		}
		t.Skip(message)
	}
	env := slices.DeleteFunc(os.Environ(), func(variable string) bool {
		key, _, _ := strings.Cut(variable, "=")
		return strings.EqualFold(key, "OSTYPE")
	})
	run := hookrun.Run([]string{bash, filepath.ToSlash(script)}, dir, env, input, 15*time.Second)
	if run.StartErr != nil || run.TimedOut {
		t.Fatalf("run Git Bash hook: start error %v, timeout %t", run.StartErr, run.TimedOut)
	}
	return Result{Code: run.Exit, Stdout: run.Stdout, Stderr: run.Stderr}
}

// Run runs script under rt from dir with payload on stdin.
func Run(t *testing.T, rt Runtime, script, dir string, payload []byte) Result {
	t.Helper()
	cmd := exec.Command(rt.Sh, script)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + rt.Path}, rt.Env...)
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if state := cmd.ProcessState; state != nil {
		cpuNanos.Add(int64(state.UserTime() + state.SystemTime()))
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return Result{Code: 0, Stdout: stdout.String(), Stderr: stderr.String()}
	case errors.As(err, &exit):
		return Result{Code: exit.ExitCode(), Stdout: stdout.String(), Stderr: stderr.String()}
	}
	t.Fatalf("run hook: %v", err)
	return Result{}
}
