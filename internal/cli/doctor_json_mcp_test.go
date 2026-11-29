package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Text mode prints the MCP and unmanaged config checks. --json left them
// out, so a CI job reading it never saw them.
func TestDoctorJSON_ListsMCPAndUnmanagedChecks(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	t.Setenv("AA_TEST_SET_TOKEN", "secret-value")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r.md"), "---\nname: r\ndescription: Style.\nglobs: \"*.go\"\n---\nbody\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "db.yaml"),
		"name: db\ncommand: no-such-binary-for-this-test\nenv:\n  KEY: ${AA_TEST_UNSET_KEY}\n  TOKEN: ${AA_TEST_SET_TOKEN}\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "shell.yaml"), "name: shell\ncommand: sh\n")
	syncProject(t)
	writeFile(t, filepath.Join(dir, ".cursor", "rules", "legacy.mdc"), "---\ndescription: x\n---\n\nold rule\n")

	out, err := runRoot(t, "doctor", "--checks", "project", "--json")
	if err != nil {
		t.Fatalf("machine state must not fail doctor --json: %v\n%s", err, out)
	}
	var got struct {
		MCPCommands []struct {
			Name    string `json:"name"`
			Command string `json:"command"`
			Found   *bool  `json:"found"`
			Path    string `json:"path"`
		} `json:"mcp_commands"`
		MCPUnsetEnv []struct {
			Name  string   `json:"name"`
			Unset []string `json:"unset"`
		} `json:"mcp_unset_env"`
		Unmanaged []struct {
			Path   string `json:"path"`
			Target string `json:"target"`
		} `json:"unmanaged"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("parse: %v\n%s", err, out)
	}
	if len(got.MCPCommands) != 2 {
		t.Fatalf("mcp_commands = %+v, want db and shell\n%s", got.MCPCommands, out)
	}
	db, shell := got.MCPCommands[0], got.MCPCommands[1]
	if db.Name != "db" || db.Command != "no-such-binary-for-this-test" || db.Found == nil || *db.Found || db.Path != "" {
		t.Errorf("db = %+v, want found false and no path", db)
	}
	if shell.Name != "shell" || shell.Found == nil || !*shell.Found || shell.Path == "" {
		t.Errorf("shell = %+v, want found true with its path", shell)
	}
	if len(got.MCPUnsetEnv) != 1 || got.MCPUnsetEnv[0].Name != "db" || strings.Join(got.MCPUnsetEnv[0].Unset, ",") != "AA_TEST_UNSET_KEY" {
		t.Errorf("mcp_unset_env = %+v, want db reading AA_TEST_UNSET_KEY", got.MCPUnsetEnv)
	}
	if len(got.Unmanaged) != 1 || got.Unmanaged[0].Path != ".cursor/rules/legacy.mdc" || got.Unmanaged[0].Target != "cursor" {
		t.Errorf("unmanaged = %+v, want the cursor rule", got.Unmanaged)
	}
	if strings.Contains(out, "secret-value") {
		t.Errorf("doctor --json printed a variable's value:\n%s", out)
	}
}

func TestDoctorJSON_EmitsEmptyMCPAndUnmanagedListsWhenClean(t *testing.T) {
	setupDoctorLintProject(t, nil)

	out, err := runRoot(t, "doctor", "--checks", "project", "--json")
	if err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, out)
	}
	for _, want := range []string{`"mcp_commands": []`, `"mcp_unset_env": []`, `"unmanaged": []`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
}

// The JSON twin of TestDoctor_ExplainsAHandWrittenAgentSyncLeavesOut:
// --json must carry what text mode says about the same file.
func TestDoctorJSON_ExplainsAHandWrittenAgentSyncLeavesOut(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".claude", "agents", "idle.md"), "---\nname: idle\ndescription: Thinks.\ntools: []\n---\nThink.\n")
	execCLI(t, "import", "claude")
	mustSync(t)

	out, _ := runRoot(t, "doctor", "--checks", "project", "--json")

	var got struct {
		Unmanaged []struct {
			Path   string `json:"path"`
			Target string `json:"target"`
			Reason string `json:"reason"`
		} `json:"unmanaged"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("parse: %v\n%s", err, out)
	}
	want := "sync leaves agent idle out of Claude Code because its tool list is empty; give it a tool, or delete the file"
	if len(got.Unmanaged) != 1 || got.Unmanaged[0].Path != ".claude/agents/idle.md" || got.Unmanaged[0].Target != "claude" || got.Unmanaged[0].Reason != want {
		t.Errorf("unmanaged = %+v, want the agent file with the reason text mode prints\n%s", got.Unmanaged, out)
	}
}
