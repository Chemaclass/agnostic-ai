package cli

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// runUpgradeVersion executes `upgrade` with the given arguments against a
// stub binary install and reports what reached the installer.
func runUpgradeVersion(t *testing.T, installed string, args ...string) (out string, installedVersion string, runs int, err error) {
	t.Helper()
	deps := upgradeDeps{
		detect: func(version string) (upgradeInfo, error) {
			return upgradeInfo{
				Path: "/tmp/agnostic-ai", Method: installBinary,
				Version: version, Latest: "2.0.0",
			}, nil
		},
		run: func(io.Writer, string) error {
			runs++
			return nil
		},
		install: func(_ io.Writer, _, version, _ string, _ *http.Client) error {
			runs++
			installedVersion = version
			return nil
		},
	}
	out, err = executeUpgradeWithTestDeps(installed, deps, args...)
	return out, installedVersion, runs, err
}

func executeUpgradeWithTestDeps(installed string, deps upgradeDeps, args ...string) (string, error) {
	root := &cobra.Command{Use: "agnostic-ai", Version: installed, SilenceUsage: true}
	root.AddCommand(newUpgradeCmdWithDeps(deps))
	root.SetArgs(append([]string{"upgrade"}, args...))
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	err := root.Execute()
	return buf.String(), err
}

func TestUpgrade_StandaloneVersionOrder(t *testing.T) {
	tests := []struct {
		name, installed, requested, install, status string
	}{
		{
			name: "ahead release candidate", installed: "v0.102.0-rc.1",
			status: "Installed version v0.102.0-rc.1 is newer than the latest release (0.101.0).",
		},
		{
			name: "ahead pseudo-version", installed: "0.101.1-0.20261203000000-a1b2c3d4e5f6",
			status: "is newer than the latest release (0.101.0).",
		},
		{
			name: "ahead stable version", installed: "0.101.1",
			status: "is newer than the latest release (0.101.0).",
		},
		{name: "earlier stable version", installed: "0.100.0", install: "0.101.0", status: "Upgraded "},
		{name: "release candidate of latest", installed: "0.101.0-rc.1", install: "0.101.0", status: "Upgraded "},
		{
			name: "pseudo-version of latest", installed: "v0.101.0-0.20261203000000-a1b2c3d4e5f6",
			install: "0.101.0", status: "Upgraded ",
		},
		{name: "unversioned development build", installed: "(devel)", install: "0.101.0", status: "Upgraded "},
		{
			name: "equal release", installed: "v0.101.0",
			status: "Already on latest (0.101.0). No binary update needed.",
		},
		{
			name: "explicit downgrade", installed: "0.102.0-rc.1", requested: "v0.100.0",
			install: "0.100.0", status: "Installed 0.100.0 at ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agnostic-ai")
			const original = "original binary bytes"
			if err := os.WriteFile(path, []byte(original), 0o700); err != nil {
				t.Fatal(err)
			}
			var installs []string
			companionChecks := 0
			deps := upgradeDeps{
				detect: func(version string) (upgradeInfo, error) {
					return upgradeInfo{Path: path, Method: installBinary, Version: version, Latest: "0.101.0"}, nil
				},
				install: func(_ io.Writer, target, version, _ string, _ *http.Client) error {
					installs = append(installs, version)
					return os.WriteFile(target, []byte(version), 0o700)
				},
				companion: &upgradeCompanionDeps{installed: func() (bool, error) {
					companionChecks++
					return false, nil
				}},
			}
			var args []string
			if tc.requested != "" {
				args = []string{"--version", tc.requested}
			}
			out, err := executeUpgradeWithTestDeps(tc.installed, deps, args...)
			if err != nil || !strings.Contains(out, tc.status) {
				t.Errorf("upgrade returned %v, want output containing %q:\n%s", err, tc.status, out)
			}
			var wantInstalls []string
			wantBytes := original
			if tc.install != "" {
				wantInstalls = []string{tc.install}
				wantBytes = tc.install
			}
			if !slices.Equal(installs, wantInstalls) {
				t.Errorf("installer calls = %v, want %v", installs, wantInstalls)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != wantBytes {
				t.Errorf("binary has %q, want %q (read error %v)", data, wantBytes, err)
			}
			wantCompanionChecks := 1
			if tc.install == "" && !versionsEqual(tc.installed, "0.101.0") {
				wantCompanionChecks = 0
			}
			if companionChecks != wantCompanionChecks {
				t.Errorf("companion checks = %d, want %d", companionChecks, wantCompanionChecks)
			}
		})
	}
}

// A pinned project names a version the installed CLI is ahead of. The
// latest-only path reported nothing to do; naming the version installs it.
func TestUpgradeVersion_InstallsAnOlderReleaseThanInstalled(t *testing.T) {
	out, got, runs, err := runUpgradeVersion(t, "2.0.0", "--version", "v1.5.0")
	if err != nil {
		t.Fatalf("upgrade --version: %v", err)
	}
	if got != "1.5.0" {
		t.Errorf("installed version = %q, want 1.5.0 with the tag's v stripped", got)
	}
	if runs != 1 {
		t.Errorf("install calls = %d, want 1", runs)
	}
	if strings.Contains(out, "Already on latest") {
		t.Errorf("reported latest for an explicitly requested version:\n%s", out)
	}
}

func TestUpgradeVersion_AcceptsATagWithoutTheVPrefix(t *testing.T) {
	_, got, _, err := runUpgradeVersion(t, "2.0.0", "--version", "1.5.0")
	if err != nil {
		t.Fatalf("upgrade --version: %v", err)
	}
	if got != "1.5.0" {
		t.Errorf("installed version = %q, want 1.5.0", got)
	}
}

func TestUpgradeVersion_RequestingTheInstalledVersionDoesNothing(t *testing.T) {
	out, _, runs, err := runUpgradeVersion(t, "2.0.0", "--version", "v2.0.0")
	if err != nil {
		t.Fatalf("upgrade --version: %v", err)
	}
	if runs != 0 {
		t.Errorf("install calls = %d, want 0 when the request is already installed", runs)
	}
	if !strings.Contains(out, "Already on 2.0.0") {
		t.Errorf("output does not say the request is already met:\n%s", out)
	}
}

func TestUpgrade_AlreadyLatestExplainsTheRemainingProjectPin(t *testing.T) {
	requiresProject(t, "1.5.0")
	writeFile(t, config.LocalOverrideFileName, "requires: \"1.6.0\"\n")
	for _, args := range [][]string{nil, {"--version", "v2.0.0"}, {"--run"}} {
		out, _, runs, err := runUpgradeVersion(t, "2.0.0", args...)
		if err != nil || runs != 0 {
			t.Errorf("upgrade %v = (%v, %d installs), want no installation", args, err, runs)
		}
		for _, want := range []string{"Project config (agnostic-ai.yaml + agnostic-ai.local.yaml)", "requires agnostic-ai 1.6.0", "upgrade --requires", "schema URL, then runs sync"} {
			if !strings.Contains(out, want) {
				t.Errorf("upgrade %v missing %q:\n%s", args, want, out)
			}
		}
		if strings.Contains(out, "Nothing to do") {
			t.Errorf("upgrade ignored remaining project work:\n%s", out)
		}
	}
	cfg, err := config.Load(".")
	if err != nil || cfg.Requires != "1.6.0" {
		t.Errorf("upgrade changed the project pin: config %v, error %v", cfg, err)
	}
	assertAbsent(t, "CLAUDE.md", ".agnostic-ai/.sync-state")
}

func TestUpgrade_AlreadyLatestDoesNotSuggestChangingAnAllowedRequirement(t *testing.T) {
	requiresProject(t, ">=1.5.0")
	out, _, _, err := runUpgradeVersion(t, "2.0.0")
	if err != nil || strings.Contains(out, "upgrade --requires") {
		t.Errorf("allowed requirement got reconciliation advice: %v\n%s", err, out)
	}
	testutil.TempCwd(t)
	out, _, _, err = runUpgradeVersion(t, "2.0.0")
	if err != nil || strings.Contains(out, "upgrade --requires") {
		t.Errorf("non-project upgrade got reconciliation advice: %v\n%s", err, out)
	}
}

func TestUpgradeVersion_CheckReportsTheTargetWithoutInstalling(t *testing.T) {
	out, _, runs, err := runUpgradeVersion(t, "2.0.0", "--version", "v1.5.0", "--check")
	if err != nil {
		t.Fatalf("upgrade --check --version: %v", err)
	}
	if runs != 0 {
		t.Errorf("install calls = %d, want 0 under --check", runs)
	}
	if !strings.Contains(out, "1.5.0") {
		t.Errorf("--check does not name the requested version:\n%s", out)
	}
}

// The tag reaches a release URL, so a value that is not a release version
// is refused up front instead of becoming a confusing 404.
func TestUpgradeVersion_RejectsATagThatIsNotAReleaseVersion(t *testing.T) {
	for _, tag := range []string{"latest", "main", "v1.5", "1.5.0/../..", "v1.5.0 && rm -rf /", ""} {
		_, _, runs, err := runUpgradeVersion(t, "2.0.0", "--version", tag)
		if err == nil {
			t.Errorf("tag %q was accepted, want a release-version error", tag)
		} else if code := errs.CodeOf(err); code != errs.CodeFlagConflict {
			t.Errorf("tag %q: code = %q, want %q: %v", tag, code, errs.CodeFlagConflict, err)
		}
		if runs != 0 {
			t.Errorf("tag %q reached the installer", tag)
		}
	}
}

// A package-manager install pins through its own package manager, so the
// flag says that rather than running the manager's plain upgrade command,
// which would fetch latest and silently ignore the requested version.
func TestUpgradeVersion_PackageManagerInstallIsRefusedWithItsOwnName(t *testing.T) {
	deps := upgradeDeps{
		detect: func(version string) (upgradeInfo, error) {
			return upgradeInfo{
				Path: "/opt/homebrew/bin/agnostic-ai", Method: installHomebrew,
				Version: version, Latest: "2.0.0", Command: upgradeCommandFor(installHomebrew),
			}, nil
		},
		run: func(io.Writer, string) error { t.Fatal("ran the package manager's latest-only command"); return nil },
		install: func(io.Writer, string, string, string, *http.Client) error {
			t.Fatal("installed a binary over a cask")
			return nil
		},
	}
	root := &cobra.Command{Use: "agnostic-ai", Version: "2.0.0", SilenceUsage: true}
	root.AddCommand(newUpgradeCmdWithDeps(deps))
	root.SetArgs([]string{"upgrade", "--version", "v1.5.0"})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})

	err := root.Execute()
	if err == nil {
		t.Fatal("homebrew install accepted --version")
	}
	if !strings.Contains(err.Error(), "homebrew") {
		t.Errorf("error does not name the install method: %v", err)
	}
}
