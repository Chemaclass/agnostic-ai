package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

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
			info:    upgradeInfo{Path: "/tmp/agnostic-ai", Method: installGoInstall, Version: "1.0.0", Latest: "1.0.0", Shadows: []string{"/usr/local/bin/agnostic-ai"}},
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
