package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// offerGuidedUpgrade makes every run interactive with a newer release
// out, so the guided upgrade asks before RunE, as on a person's
// terminal. Installing fails the test.
func offerGuidedUpgrade(t *testing.T) {
	t.Helper()
	// automaticUpgradeAllowed reads these; a CI runner sets CI.
	for _, name := range []string{"CI", envNoUpdateCheck, envUpgradeInProgress, "AGNOSTIC_AI_TARGET"} {
		t.Setenv(name, "")
	}
	eligible, deps, version := guidedUpgradeEligible, guidedUpgradeRunDeps, runningVersion
	t.Cleanup(func() { guidedUpgradeEligible, guidedUpgradeRunDeps, runningVersion = eligible, deps, version })
	runningVersion = "0.81.0"
	guidedUpgradeEligible = func(c *cobra.Command, v string) bool { return automaticUpgradeAllowed(c, v, true) }
	guidedUpgradeRunDeps = func() guidedUpgradeDeps {
		return guidedUpgradeDeps{
			check:   func(string) (upgradeOffer, error) { return upgradeOffer{Latest: "0.82.0"}, nil },
			project: os.Getwd,
			install: func(io.Writer, string, string) (string, error) {
				t.Error("installed an upgrade")
				return "", io.EOF
			},
		}
	}
}

// Every flag check this branch added runs in PreRunE, so on a run the
// guided upgrade would ask about, a flag mistake fails with the flag
// error code before the prompt shows or stdin is read.
func TestGuidedUpgrade_FlagMistakesFailBeforeThePrompt(t *testing.T) {
	for _, args := range [][]string{
		{"conversations", "start", "--tool", "typo"},
		{"approvals", "log", "--since", "-1h"},
		{"doctor", "--checks", "typo"},
		{"doctor", "rtk", "--command", " "},
		{"explain", "--inputs", "x"},
		{"import", "claude", "--diff"},
		{"import", "reconcile", "--base", "a", "--migrated", "b", "--upstream", "c", "--map", "nope"},
		{"init", "--preset", "typo"},
		{"mailbox", "accept", "th_1", "--n", "0"},
		{"mailbox", "stats", "--since", "yesterday"},
		{"mcp", "tools", "--timeout", "0s"},
		{"memory", "import", "--from", "typo"},
		{"new", "rule", "x", "--dir", "../out"},
		{"revert", "--only", "claude", "--except", "codex"},
		{"serve", "--addr", "nope"},
		{"view", "--scope", "user", "--dir", "."},
		{"why", "x", "--format", "yaml"},
		{"graph", "--kind", "typo"},
		{"verify", "--evaluation", "smoke"},
		{"sync", "--jobs", "-1"},
		{"companion", "update-app", "--app", "/Applications/Missing.app", "--version", "typo"},
		{"companion", "install-command", "--app", "Agnostic.app"},
		{"packs", "add", "./pack", "--name", "../bad"},
		{"migrate", "--only", "typo"},
		{"view", "--addr", "nope"},
		{"serve", "--dir", "missing"},
		{"view", "--dir", "missing"},
		{"mcp", "tools", "--dir", "missing"},
		{"memory", "import", "--path", "missing"},
		{"memory", "import", "--path", "agnostic-ai.yaml"},
		{"conversations", "start", "--brief-file", "missing.md"},
		{"conversations", "start", "--brief-file", "."},
		{"explain", "--file", "README.md", "--target", "gemini"},
		{"explain", "--file", "../outside.md", "--target", "claude"},
		{"explain", "--file", ".", "--target", "claude"},
		{"explain", "--context", "--target", "claude", "--file", "../outside.md"},
		{"lint", "--files"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			newProject(t)
			offerGuidedUpgrade(t)
			var out bytes.Buffer
			root := NewRootCmd("test")
			root.SetIn(failingReader{t})
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(args)

			err := root.Execute()

			if errs.CodeOf(err) != errs.CodeFlagConflict {
				t.Errorf("err = %v, want %s", err, errs.CodeFlagConflict)
			}
			if strings.Contains(out.String(), "Update available") {
				t.Errorf("the guided upgrade asked before the flag check:\n%s", out.String())
			}
		})
	}
}

func TestGuidedUpgrade_ProjectFlagMistakesFailBeforeThePrompt(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code errs.Code
	}{
		{[]string{"graph", "--spec", "missing"}, errs.CodeFlagConflict},
		{[]string{"graph", "--target", "codex"}, errs.CodeSyncTargetUnknown},
		{[]string{"explain", "--file", "README.md", "--target", "codex"}, errs.CodeSyncTargetUnknown},
		{[]string{"explain", "--context", "--target", "codex"}, errs.CodeSyncTargetUnknown},
		{[]string{"new", "rule", "style", "--scope", "local", "--dir", "src"}, errs.CodeFlagConflict},
		{[]string{"import", "reconcile", "--base", "a", "--migrated", "b", "--upstream", "c", "--map", "old=wrong"}, errs.CodeFlagConflict},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			newProject(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
			writeFile(t, ".agnostic-ai/rules/style.md", "---\nname: style\n---\nStyle.\n")
			offerGuidedUpgrade(t)
			var out bytes.Buffer
			root := NewRootCmd("test")
			root.SetIn(failingReader{t})
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs(tc.args)
			if err := root.Execute(); errs.CodeOf(err) != tc.code {
				t.Errorf("err = %v, want %s", err, tc.code)
			}
			if strings.Contains(out.String(), "Update available") {
				t.Errorf("unexpected upgrade offer:\n%s", out.String())
			}
		})
	}
}

func TestGuidedUpgrade_ValidGraphFilterOffersThenRunsOnDecline(t *testing.T) {
	newProject(t)
	writeFile(t, ".agnostic-ai/rules/style.md", "---\nname: style\n---\nStyle.\n")
	offerGuidedUpgrade(t)
	loads := countProjectLoads(t)
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetIn(strings.NewReader("n\n"))
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"graph", "--spec", "style"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if *loads != 1 {
		t.Errorf("loaded the project %d times, want 1", *loads)
	}
	if !strings.Contains(out.String(), "Update available") || !strings.Contains(out.String(), "style") {
		t.Errorf("want the upgrade offer and filtered graph:\n%s", out.String())
	}
}

func TestGuidedUpgrade_InvalidProjectFlagsCleanTemporaryBuiltins(t *testing.T) {
	for _, args := range [][]string{
		{"graph", "--spec", "missing"},
		{"explain", "--context", "--target", "cursor"},
		{"new", "rule", "style", "--scope", "local", "--dir", "src"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			builtinProject(t, "memory")
			builtinCache(t, false)
			writeFile(t, ".agnostic-ai/rules/style.md", "---\nname: style\n---\nStyle.\n")
			offerGuidedUpgrade(t)
			if _, _, err := runSplit(t, args...); err == nil {
				t.Error("expected a project flag error")
			}
			assertNoBuiltinFallback(t)
		})
	}
}

func TestGuidedUpgrade_AcceptingAfterProjectChecksCleansTemporaryBuiltins(t *testing.T) {
	builtinProject(t, "memory")
	builtinCache(t, false)
	offerGuidedUpgrade(t)
	base := guidedUpgradeRunDeps
	guidedUpgradeRunDeps = func() guidedUpgradeDeps {
		deps := base()
		deps.install = func(io.Writer, string, string) (string, error) { return "/tool", nil }
		deps.run = func(string, string, []string, io.Writer) (string, error) { return "agnostic-ai version 0.82.0", nil }
		return deps
	}
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetIn(strings.NewReader("y\n"))
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"graph", "--target", "claude"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "Upgrade complete") {
		t.Fatalf("expected a completed upgrade, got %v\n%s", err, out.String())
	}
	assertNoBuiltinFallback(t)
}

func assertNoBuiltinFallback(t *testing.T) {
	t.Helper()
	leftover, err := filepath.Glob(filepath.Join(os.TempDir(), "agnostic-ai-builtin-*"))
	if err != nil || len(leftover) != 0 {
		t.Errorf("temporary builtin directories after command: %v, %v", leftover, err)
	}
}

func TestGuidedUpgrade_ReconcileChecksRevisionAncestryBeforeThePrompt(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "commit", "--allow-empty", "-qm", "child")
	offerGuidedUpgrade(t)
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetIn(failingReader{t})
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"import", "reconcile", "--base", "HEAD", "--migrated", "HEAD^", "--upstream", "HEAD", "--map", "native=.agnostic-ai/skills"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "ancestor") {
		t.Errorf("expected ancestry error, got %v", err)
	}
	if strings.Contains(out.String(), "Update available") {
		t.Errorf("unexpected upgrade offer:\n%s", out.String())
	}
}

func TestGuidedUpgrade_ReconcileChecksMigrationTreeBeforeThePrompt(t *testing.T) {
	dir := setupGitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, "native/example/SKILL.md", "Example skill.")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "before migration")
	offerGuidedUpgrade(t)
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetIn(failingReader{t})
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"import", "reconcile", "--base", "HEAD", "--migrated", "HEAD", "--upstream", "HEAD", "--map", "native=.agnostic-ai/skills"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "no canonical counterpart") {
		t.Errorf("expected incomplete migration error, got %v", err)
	}
	if strings.Contains(out.String(), "Update available") {
		t.Errorf("unexpected upgrade offer:\n%s", out.String())
	}
}

// The seam reaches the prompt: a run with good flags is asked first.
func TestGuidedUpgrade_AsksBeforeARunWithGoodFlags(t *testing.T) {
	testutil.TempCwd(t)
	t.Setenv(envUserRoot, filepath.Join(t.TempDir(), "home"))
	offerGuidedUpgrade(t)
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetIn(strings.NewReader("n\n"))
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"approvals", "log"})

	_ = root.Execute()

	if !strings.Contains(out.String(), "Update available: 0.81.0 -> 0.82.0") {
		t.Errorf("the guided upgrade did not ask:\n%s", out.String())
	}
}
