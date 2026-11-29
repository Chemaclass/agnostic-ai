package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// excludedGroups names the commands with subcommands that this test
// leaves out, each with the reason.
var excludedGroups = map[string]string{
	// `import <source>...` takes tool names and paths, so any word is a
	// source. An unknown one fails later as an unknown import source.
	"import": "import takes its sources as arguments",
	// doctor is not a help-only group: bare `doctor` runs the checks, and
	// today it ignores extra arguments. Rejecting them would fail command
	// lines that work now, which is a separate decision.
	"doctor": "doctor runs its checks and ignores extra arguments",
}

func TestGroupCommands_RejectAnUnknownSubcommand(t *testing.T) {
	root := NewRootCmd("test")
	var groups [][]string
	var walk func(cmd *cobra.Command, path []string)
	walk = func(cmd *cobra.Command, path []string) {
		if cmd.HasSubCommands() {
			groups = append(groups, path)
		}
		for _, sub := range cmd.Commands() {
			walk(sub, append(append([]string{}, path...), sub.Name()))
		}
	}
	walk(root, nil)
	if len(groups) < 6 {
		t.Fatalf("found %d group commands, want the root and at least hook, memory, handoff, mailbox and conversations", len(groups))
	}

	for _, path := range groups {
		name := strings.Join(path, " ")
		t.Run("agnostic-ai "+name, func(t *testing.T) {
			if why, ok := excludedGroups[name]; ok {
				t.Skip(why)
			}
			// Find and ValidateArgs are the two checks Execute runs before
			// a command starts, so no group command runs here.
			cmd, rest, err := root.Find(append(append([]string{}, path...), "zzbogus"))
			if err == nil {
				err = cmd.ValidateArgs(rest)
			}

			if err == nil || !strings.Contains(err.Error(), `unknown command "zzbogus"`) {
				t.Errorf("err = %v, want an unknown command error", err)
			}
		})
	}
}

func TestGroupCommands_UnknownSubcommandFailsAndSuggestsTheCloseOne(t *testing.T) {
	cases := []struct {
		group, typo, want string
	}{
		{"hook", "memori", "memory"},
		{"memory", "lnt", "lint"},
		{"handoff", "lst", "list"},
		{"mailbox", "sned", "send"},
		{"conversations", "strat", "start"},
	}
	for _, c := range cases {
		t.Run(c.group, func(t *testing.T) {
			out, err := runCLI(t, c.group, c.typo)

			want := `unknown command "` + c.typo + `" for "agnostic-ai ` + c.group + `"`
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("err = %v, want %s\n%s", err, want, out)
			}
			if !strings.Contains(err.Error(), "Did you mean this?\n\t"+c.want) {
				t.Errorf("err = %v, want it to suggest %s", err, c.want)
			}

			_, err = runCLI(t, c.group, "bogus")

			if err == nil || !strings.Contains(err.Error(), `unknown command "bogus"`) {
				t.Errorf("%s bogus: err = %v, want an unknown command error", c.group, err)
			}
			if err != nil && strings.Contains(err.Error(), "Did you mean") {
				t.Errorf("%s bogus: err = %v, want no suggestion for a far word", c.group, err)
			}
		})
	}
}

func TestGroupCommands_BareGroupStillPrintsHelp(t *testing.T) {
	for _, group := range []string{"hook", "memory", "handoff", "mailbox", "conversations"} {
		t.Run(group, func(t *testing.T) {
			out, err := runCLI(t, group)

			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
			if !strings.Contains(out, "agnostic-ai "+group+" [command]") || !strings.Contains(out, "Available Commands:") {
				t.Errorf("output is not the %s help:\n%s", group, out)
			}
		})
	}
}

// A bare group only prints its help. The wrappers that every running
// command gets, the CPU profile and the guided upgrade, must not start:
// the profile would truncate the file named here.
func TestGroupCommands_BareGroupRunsNoCommandWrapper(t *testing.T) {
	for _, group := range []string{"hook", "memory", "handoff", "mailbox", "conversations", "mcp"} {
		t.Run(group, func(t *testing.T) {
			profile := filepath.Join(t.TempDir(), "cpu.pprof")
			if err := os.WriteFile(profile, []byte("sentinel"), 0o600); err != nil {
				t.Fatalf("%s: %v", profile, err)
			}
			t.Setenv("AGNOSTIC_AI_PROFILE", profile)

			out, err := runCLI(t, group)

			if err != nil {
				t.Errorf("err = %v, want none", err)
			}
			if !strings.Contains(out, "agnostic-ai "+group+" [command]") {
				t.Errorf("output is not the %s help:\n%s", group, out)
			}
			got, err := os.ReadFile(profile)
			if err != nil {
				t.Fatalf("%s: %v", profile, err)
			}
			if string(got) != "sentinel" {
				t.Errorf("the profile file was rewritten (%d bytes), want it untouched", len(got))
			}
		})
	}
}
