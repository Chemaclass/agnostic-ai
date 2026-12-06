package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeProjectProbes replaces the probe runner. Each call takes the next
// outcome: "slow" is a probe that ran out of time, "fail" one that failed
// otherwise, and any other text is what the binary prints. It returns
// the probes run.
func fakeProjectProbes(t *testing.T, outcomes ...string) *[]string {
	t.Helper()
	var ran []string
	prev := runProjectProbe
	t.Cleanup(func() { runProjectProbe = prev })
	runProjectProbe = func(cmd *exec.Cmd) error {
		probe := strings.Join(cmd.Args[1:], " ")
		ran = append(ran, probe)
		if len(outcomes) == 0 {
			t.Fatalf("unexpected probe %q", probe)
		}
		next := outcomes[0]
		outcomes = outcomes[1:]
		switch next {
		case "slow":
			return fmt.Errorf("signal: killed: %w", context.DeadlineExceeded)
		case "fail":
			return errors.New("exit status 1")
		}
		_, _ = fmt.Fprint(cmd.Stdout, next)
		return nil
	}
	return &ran
}

// A first start of a freshly installed binary can outlast the probe
// deadline; the version probe is tried once more, and the capability
// probe gets a deadline of its own (#4841).
func TestResolveProjectBinary_RetriesAVersionProbeThatRanOutOfTime(t *testing.T) {
	root := t.TempDir()
	projectContractBinary(t, root, "0.81.0")
	ran := fakeProjectProbes(t, "slow", "agnostic-ai 0.81.0\n", "")
	if _, err := resolveProjectBinary(root, projectPackage{}, "", false); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if want := []string{"--version", "--version", "project --help"}; !slices.Equal(*ran, want) {
		t.Errorf("probes = %q, want %q", *ran, want)
	}
}

// A binary that runs out of time twice is still refused.
func TestResolveProjectBinary_RefusesAVersionProbeThatRunsOutOfTimeTwice(t *testing.T) {
	root := t.TempDir()
	projectContractBinary(t, root, "0.81.0")
	ran := fakeProjectProbes(t, "slow", "slow")
	_, err := resolveProjectBinary(root, projectPackage{}, "", false)
	if err == nil || !strings.Contains(err.Error(), "cannot report its version") {
		t.Fatalf("resolve: %v, want the version refusal", err)
	}
	if len(*ran) != 2 {
		t.Errorf("probes = %q, want two version probes", *ran)
	}
}

// Any other failure is not retried.
func TestResolveProjectBinary_DoesNotRetryAFailedVersionProbe(t *testing.T) {
	root := t.TempDir()
	projectContractBinary(t, root, "0.81.0")
	ran := fakeProjectProbes(t, "fail")
	if _, err := resolveProjectBinary(root, projectPackage{}, "", false); err == nil {
		t.Fatal("resolve: want an error for a binary whose version probe fails")
	}
	if len(*ran) != 1 {
		t.Errorf("probes = %q, want one", *ran)
	}
}

// A real probe killed at its deadline is told apart from other failures:
// the binary hangs on its first start only.
func TestResolveProjectBinary_RetriesAVersionProbeKilledAtItsDeadline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX binary fixture")
	}
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "started")
	local := filepath.Join(root, "node_modules", ".bin", "agnostic-ai")
	writeFile(t, local, "#!/bin/sh\nif [ ! -e '"+marker+"' ]; then : > '"+marker+"'; exec sleep 30; fi\nif [ \"$1\" = --version ]; then echo 'agnostic-ai 0.81.0'; fi\n")
	if err := os.Chmod(local, 0o755); err != nil {
		t.Fatal(err)
	}
	prev := projectProbeTimeout
	projectProbeTimeout = 2 * time.Second
	t.Cleanup(func() { projectProbeTimeout = prev })
	if _, err := resolveProjectBinary(root, projectPackage{}, "", false); err != nil {
		t.Fatalf("resolve: %v", err)
	}
}
