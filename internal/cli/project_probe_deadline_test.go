package cli

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// fakeProjectProbes replaces the probe runner: each call takes the next
// outcome, where "slow" stands for a probe that ran out of time, and any
// other text is what the binary prints. It returns the probes run.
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
		if next == "slow" {
			return fmt.Errorf("signal: killed: %w", context.DeadlineExceeded)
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
	ran := fakeProjectProbes(t, "")
	if _, err := resolveProjectBinary(root, projectPackage{}, "", false); err == nil {
		t.Fatal("resolve: want an error for a binary that reports no version")
	}
	if len(*ran) != 1 {
		t.Errorf("probes = %q, want one", *ran)
	}
}
