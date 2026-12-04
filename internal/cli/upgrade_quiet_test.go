package cli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The real runner hands the child's stdout and stderr to os/exec as two
// writers over the same out, so both streams write to it at once.
func TestRefreshCompanionForUpgrade_QuietTakesBothStreamsAtOnce(t *testing.T) {
	deps := upgradeCompanionDeps{
		run: func(_, _ string, args []string, out io.Writer) (string, error) {
			if args[0] == "--version" {
				return "agnostic-ai version 1.0.0", nil
			}
			var streams sync.WaitGroup
			for _, line := range []string{"! stdout warning\n", "! stderr warning\n"} {
				streams.Go(func() {
					for range 200 {
						_, _ = io.WriteString(out, line)
					}
				})
			}
			streams.Wait()
			return "", nil
		},
	}
	var out bytes.Buffer
	if err := refreshCompanionForUpgrade(&out, true, upgradeInfo{Path: "/tool", Version: "1.0.0"}, "1.0.0", deps); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"! stdout warning\n", "! stderr warning\n"} {
		if got := strings.Count(out.String(), want); got != 200 {
			t.Errorf("%q printed %d times, want 200", want, got)
		}
	}
}

// The CLI install and the companion refresh both report the provenance
// result through checkReleaseProvenance, so --quiet keeps it on both.
func TestUpgradeCommand_QuietKeepsTheProvenanceResult(t *testing.T) {
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	t.Setenv(companionapp.VerifyAttestationEnv, "")
	unchecked := func(out io.Writer) error {
		return companionapp.CheckReleaseProvenance(out, []byte("archive"), "asset.tar.gz", "2.0.0", func(string, string) error {
			return companionapp.ProvenanceUnchecked{Reason: "the GitHub CLI (gh) is not installed"}
		})
	}
	verified := func(out io.Writer) error {
		return companionapp.CheckReleaseProvenance(out, []byte("archive"), "asset.tar.gz", "2.0.0", func(string, string) error { return nil })
	}
	const uncheckedLine = "Build provenance not checked: the GitHub CLI (gh) is not installed. The checksum matched.\n"
	const verifiedLine = "Build provenance verified with gh attestation verify.\n"
	companionOnly := upgradeInfo{Path: "/tool", Method: installHomebrew, Version: "2.0.0", Latest: "2.0.0"}
	cliInstall := upgradeInfo{Path: "/tool", Method: installBinary, Version: "1.0.0", Latest: "2.0.0"}
	for _, tc := range []struct {
		name      string
		info      upgradeInfo
		companion bool
		result    func(io.Writer) error
		want      string
	}{
		{"companion only refresh, unchecked", companionOnly, true, unchecked, uncheckedLine},
		{"companion only refresh, verified", companionOnly, true, verified, verifiedLine},
		{"CLI install, unchecked", cliInstall, false, unchecked, uncheckedLine},
		{"CLI install, verified", cliInstall, false, verified, verifiedLine},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			deps := upgradeDeps{
				detect: func(string) (upgradeInfo, error) { return tc.info, nil },
				install: func(out io.Writer, _, _, _ string, _ *http.Client) error {
					_, _ = io.WriteString(out, "Downloading the archive.\n")
					return tc.result(out)
				},
			}
			if tc.companion {
				deps.companion = &upgradeCompanionDeps{
					installed: func() (bool, error) { return true, nil },
					current:   func() (string, bool, error) { return "1.0.0", true, nil },
					run: func(_, _ string, args []string, out io.Writer) (string, error) {
						if args[0] == "--version" {
							return "agnostic-ai version 2.0.0", nil
						}
						_, _ = io.WriteString(out, "Downloading the companion for agnostic-ai 2.0.0.\n")
						err := tc.result(out)
						_, _ = io.WriteString(out, "Companion installed.\n")
						return "", err
					},
				}
			}
			root := NewRootCmd("1.0.0")
			for _, command := range root.Commands() {
				if command.Name() == "upgrade" {
					root.RemoveCommand(command)
				}
			}
			root.AddCommand(newUpgradeCmdWithDeps(deps))
			root.SetArgs([]string{"upgrade", "-q"})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(io.Discard)
			if err := root.Execute(); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("stdout = %q, want the provenance result %q", out.String(), tc.want)
			}
			if strings.Contains(out.String(), "Companion installed.") || strings.Contains(out.String(), "Downloading the companion") {
				t.Errorf("stdout = %q, want companion progress dropped", out.String())
			}
		})
	}
}

func TestUpgradeCommand_QuietSilencesCompanionRefresh(t *testing.T) {
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	for _, tc := range []struct {
		name, command string
		installErr    error
		want          string
	}{
		{name: "default prints the install output", command: "upgrade", want: "Downloading companion\n! companion warning\nCompanion installed.\n"},
		{name: "quiet keeps the warning only", command: "upgrade -q", want: "! companion warning\n"},
		{name: "quiet keeps the output of a failed install", command: "upgrade -q", installErr: errors.New("build failed"), want: "Downloading companion\n! companion warning\nCompanion installed.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			installs := 0
			deps := upgradeDeps{
				detect: func(string) (upgradeInfo, error) {
					return upgradeInfo{Path: "/tool", Method: installHomebrew, Version: "1.0.0", Latest: "1.0.0"}, nil
				},
				companion: &upgradeCompanionDeps{
					installed: func() (bool, error) { return true, nil },
					current:   func() (string, bool, error) { return "0.9.0", true, nil },
					run: func(_, _ string, args []string, out io.Writer) (string, error) {
						if args[0] == "--version" {
							return "agnostic-ai version 1.0.0", nil
						}
						installs++
						_, _ = io.WriteString(out, "Downloading companion\n! companion warning\nCompanion installed.\n")
						return "", tc.installErr
					},
				},
			}
			root := NewRootCmd("1.0.0")
			for _, command := range root.Commands() {
				if command.Name() == "upgrade" {
					root.RemoveCommand(command)
				}
			}
			root.AddCommand(newUpgradeCmdWithDeps(deps))
			root.SetArgs(strings.Fields(tc.command))
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(io.Discard)
			err := root.Execute()
			if !errors.Is(err, tc.installErr) {
				t.Errorf("err = %v, want %v", err, tc.installErr)
			}
			if installs != 1 {
				t.Errorf("companion installs = %d, want 1", installs)
			}
			got := out.String()
			if _, rest, found := strings.Cut(got, "No binary update needed.\n"); found {
				got = rest
			}
			if got != tc.want {
				t.Errorf("companion output = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUpgradeCommand_QuietSilencesStatusLines(t *testing.T) {
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	goInstall := upgradeCommandFor(installGoInstall)
	for _, tc := range []struct {
		name, command string
		info          upgradeInfo
		want          string
	}{
		{
			name:    "already on latest prints nothing",
			command: "upgrade -q",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "1.0.0"},
		},
		{
			name:    "a copy that wins on PATH stays, with its path",
			command: "upgrade -q",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "1.0.0", Shadows: []string{"/usr/local/bin/agnostic-ai"}, Notes: []string{"another copy wins on PATH"}},
			want:    "! PATH shadow: /usr/local/bin/agnostic-ai\n! another copy wins on PATH\n",
		},
		{
			name:    "a failed release lookup stays",
			command: "upgrade -q",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", LatestError: errors.New("rate limited"), Command: goInstall},
			want:    "! Latest release unknown (rate limited)\n",
		},
		{
			name:    "package manager upgrade prints nothing of its own",
			command: "upgrade --quiet",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "2.0.0", Command: goInstall},
		},
		{
			name:    "binary upgrade prints nothing of its own",
			command: "upgrade -q",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installBinary, Version: "1.0.0", Latest: "2.0.0"},
		},
		{
			name:    "requested version prints nothing of its own",
			command: "upgrade -q --version 1.5.0",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installBinary, Version: "1.0.0", Latest: "2.0.0"},
		},
		{
			name:    "notes are warnings and stay",
			command: "upgrade -q",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "1.0.0", Notes: []string{"shadow detected"}},
			want:    "! shadow detected\n",
		},
		{
			name:    "check still prints its report",
			command: "upgrade --check -q",
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "1.0.0"},
			want:    "Install method: " + installGoInstall.String() + "\nBinary:         /tmp/agnostic-ai\nInstalled:      1.0.0\nLatest:         1.0.0\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			deps := upgradeDeps{
				detect:  func(string) (upgradeInfo, error) { return tc.info, nil },
				run:     func(io.Writer, string) error { return nil },
				install: func(io.Writer, string, string, string, *http.Client) error { return nil },
			}
			root := NewRootCmd("1.0.0")
			for _, command := range root.Commands() {
				if command.Name() == "upgrade" {
					root.RemoveCommand(command)
				}
			}
			root.AddCommand(newUpgradeCmdWithDeps(deps))
			root.SetArgs(strings.Fields(tc.command))
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(io.Discard)
			if err := root.Execute(); err != nil {
				t.Fatalf("execute %q: %v", tc.command, err)
			}
			if out.String() != tc.want {
				t.Errorf("stdout = %q, want %q", out.String(), tc.want)
			}
		})
	}
}

func TestUpgradeCommand_DefaultVerbosityKeepsStatusLines(t *testing.T) {
	prev := verbosity
	t.Cleanup(func() { verbosity = prev })
	testutil.Chdir(t, t.TempDir())
	deps := upgradeDeps{
		detect: func(string) (upgradeInfo, error) {
			return upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "1.0.0"}, nil
		},
	}
	root := NewRootCmd("1.0.0")
	for _, command := range root.Commands() {
		if command.Name() == "upgrade" {
			root.RemoveCommand(command)
		}
	}
	root.AddCommand(newUpgradeCmdWithDeps(deps))
	root.SetArgs([]string{"upgrade"})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(io.Discard)
	if err := root.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}
	for _, want := range []string{"Install method:", "Already on latest (1.0.0). No binary update needed."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("stdout missing %q\nfull:\n%s", want, out.String())
		}
	}
}
