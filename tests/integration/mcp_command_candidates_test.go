package integration

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestMCPCommandCandidates_SyncAndDriftAcrossTargets(t *testing.T) {
	binary := builtBinary(t)
	dir := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.WriteFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor]\n")
	testutil.WriteFile(t, filepath.Join(dir, "agnostic.packs.lock"), "version: 1\npacks: [{name: demo, source: demo}]\n")
	testutil.WriteFile(t, filepath.Join(dir, ".agnostic-ai", "packs", "demo", "mcps", "phel.yaml"), `name: phel
type: stdio
command-candidates:
  - command: ./vendor/bin/phel
    args: [mcp]
  - command: php
    args: [phel.phar, mcp]
    when-exists: phel.phar
  - command: phel
    args: [mcp]
`)
	run := func(args ...string) (string, error) {
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	sync := func() {
		t.Helper()
		if out, err := run("sync", "--gitignore=off"); err != nil {
			t.Fatalf("sync: %v\n%s", err, out)
		}
	}
	sync()
	assertMCPCandidateLaunch(t, dir, "phel", []string{"mcp"})

	testutil.WriteFile(t, filepath.Join(dir, "phel.phar"), "")
	sync()
	assertMCPCandidateLaunch(t, dir, "php", []string{"phel.phar", "mcp"})

	testutil.WriteFile(t, filepath.Join(dir, "vendor", "bin", "phel"), "")
	out, err := run("sync", "--check", "--gitignore=off")
	if err == nil {
		t.Errorf("sync --check missed the changed command:\n%s", out)
	}
	for _, file := range []string{".mcp.json", ".cursor/mcp.json", ".codex/config.toml"} {
		if !strings.Contains(filepath.ToSlash(out), file) {
			t.Errorf("drift did not name %s:\n%s", file, out)
		}
	}
	sync()
	assertMCPCandidateLaunch(t, dir, "./vendor/bin/phel", []string{"mcp"})

	out, err = run("doctor", "--checks", "project", "--json")
	if err != nil {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	var doctor struct {
		Commands []struct{ Name, Command string } `json:"mcp_commands"`
	}
	if err := json.Unmarshal([]byte(out), &doctor); err != nil {
		t.Fatalf("doctor JSON: %v\n%s", err, out)
	}
	if len(doctor.Commands) != 1 || doctor.Commands[0].Name != "phel" || doctor.Commands[0].Command != "./vendor/bin/phel" {
		t.Errorf("doctor checked %+v, want the selected phel command", doctor.Commands)
	}

	testutil.WriteFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "phel.yaml"), "command: ./bin/phel\n")
	sync()
	assertMCPCandidateLaunch(t, dir, "./bin/phel", nil)
}

type mcpCandidateLaunch struct {
	Command string   `json:"command" toml:"command"`
	Args    []string `json:"args" toml:"args"`
}

func assertMCPCandidateLaunch(t *testing.T, dir, command string, args []string) {
	t.Helper()
	for _, file := range []string{".mcp.json", ".cursor/mcp.json"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		must(t, err)
		var doc struct {
			Servers map[string]mcpCandidateLaunch `json:"mcpServers"`
		}
		must(t, json.Unmarshal(data, &doc))
		if got := doc.Servers["phel"]; got.Command != command || !slices.Equal(got.Args, args) {
			t.Errorf("%s has %+v, want command %q and args %v", file, got, command, args)
		}
	}
	var config struct {
		Servers map[string]mcpCandidateLaunch `toml:"mcp_servers"`
	}
	_, err := toml.DecodeFile(filepath.Join(dir, ".codex", "config.toml"), &config)
	must(t, err)
	if got := config.Servers["phel"]; got.Command != command || !slices.Equal(got.Args, args) {
		t.Errorf("Codex config has %+v, want command %q and args %v", got, command, args)
	}
}

func TestMCPCommandCandidates_SyncWarnsWhenNoEntryMatches(t *testing.T) {
	binary := builtBinary(t)
	dir := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.WriteFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	testutil.WriteFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "phel.yaml"), `name: phel
command-candidates:
  - command: ./vendor/bin/phel
  - command: php
    when-exists: phel.phar
`)
	cmd := exec.Command(binary, "sync", "--gitignore=off")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	for _, text := range []string{"no usable command candidate", "./vendor/bin/phel", "phel.phar"} {
		if !strings.Contains(string(out), text) {
			t.Errorf("sync omitted %q from its warning:\n%s", text, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("server with no candidate should not produce .mcp.json, stat: %v", err)
	}
}

func TestMCPCommandCandidates_CommittedOutputsUseSharedSelection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	binary := builtBinary(t)
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	tests := []struct{ name, fields, cursorCommand string }{
		{"local-command", "command: local-launch\n", "local-launch"},
		{"local-candidate", "command-candidates: [{command: local-launch}]\n", "local-launch"},
		{"local-unavailable", "command-candidates: [{command: ./missing-launch}]\n", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			run := func(exe string, args ...string) ([]byte, error) {
				cmd := exec.Command(exe, args...)
				cmd.Dir = dir
				return cmd.CombinedOutput()
			}
			if out, err := run("git", "init", "-q"); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			testutil.WriteFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor]\ngitignore:\n  enabled: true\n  commit: [claude:mcps]\n")
			testutil.WriteFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "phel.yaml"), "command-candidates: [{command: ./shared-launch, args: [mcp]}]\n")
			testutil.WriteFile(t, filepath.Join(dir, "shared-launch"), "")
			testutil.WriteFile(t, filepath.Join(dir, ".agnostic-ai", "local", "mcps", "phel.yaml"), tc.fields)

			if out, err := run(binary, "sync"); err != nil {
				t.Fatalf("sync: %v\n%s", err, out)
			}
			assertLaunch := func(file, command string, args []string) {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, file))
				must(t, err)
				var doc struct {
					Servers map[string]mcpCandidateLaunch `json:"mcpServers"`
				}
				must(t, json.Unmarshal(data, &doc))
				if got := doc.Servers["phel"]; got.Command != command || !slices.Equal(got.Args, args) {
					t.Errorf("%s has %+v, want command %q and args %v", file, got, command, args)
				}
			}
			assertLaunch(".mcp.json", "./shared-launch", []string{"mcp"})
			var exit *exec.ExitError
			if out, err := run("git", "check-ignore", "--", ".mcp.json"); err == nil {
				t.Errorf("git ignores the committed MCP file:\n%s", out)
			} else if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Errorf("git check-ignore: %v\n%s", err, out)
			}
			if tc.cursorCommand != "" {
				assertLaunch(".cursor/mcp.json", tc.cursorCommand, nil)
			} else if _, err := os.Stat(filepath.Join(dir, ".cursor", "mcp.json")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("local selection matched no file, stat Cursor MCP file: %v", err)
			}
		})
	}
}
