package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestRenderPackApply_CapturesNativeMCPAndSkillFiles(t *testing.T) {
	project := testutil.TempCwd(t)
	testutil.WriteFile(t, "vendor/bin/demo", "local candidate fixture\n")
	server, err := spec.ParseYAMLBytes(spec.KindMCP, []byte(`name: demo.server
command-candidates:
  - command: ./vendor/bin/demo
    args: [mcp, stdio]
  - command: demo-mcp
tools:
  search:
    output_token_limit: 1000
`))
	if err != nil {
		t.Fatal(err)
	}
	assets := t.TempDir()
	asset := filepath.Join(assets, "references", ".mcp.json")
	const assetText = `{"mcpServers":{"example":{"command":"bundled-example"}}}`
	testutil.WriteFile(t, asset, assetText)
	if err := os.Chmod(asset, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(asset)
	if err != nil {
		t.Fatal(err)
	}
	pack := spec.NewBundle([]spec.Entry{server, {
		Kind: spec.KindSkill, Name: "guide", Path: filepath.Join(assets, "SKILL.md"), Body: "Read the reference.\n",
	}})
	if issues := pack.ResolveMCPCommandCandidates(project); len(issues) != 0 {
		t.Fatalf("resolve candidates: %v", issues)
	}
	targets := []string{"claude", "codex", "cursor"}
	mcps, skills, skipped, err := renderPackApply(&config.Config{}, pack, targets)
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 0 || len(mcps) != len(targets) || len(skills) != len(targets) {
		t.Fatalf("got %d servers, %d skills, and skips %+v", len(mcps), len(skills), skipped)
	}
	mcpPaths := map[string]string{"claude": ".mcp.json", "codex": ".codex/config.toml", "cursor": ".cursor/mcp.json"}
	for _, mcp := range mcps {
		if mcp.path != mcpPaths[mcp.target] || mcp.name != server.Name {
			t.Errorf("unexpected native server %s at %s for %s", mcp.name, mcp.path, mcp.target)
		}
		var launch struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		if err := json.Unmarshal(mcp.value, &launch); err != nil {
			t.Fatal(err)
		}
		if launch.Command != "./vendor/bin/demo" || !slices.Equal(launch.Args, []string{"mcp", "stdio"}) {
			t.Errorf("%s did not render the first candidate: %+v", mcp.target, launch)
		}
		if mcp.target == "codex" {
			if mcp.container != "mcp_servers" || !strings.HasPrefix(string(mcp.table), "[mcp_servers.\"demo.server\"]\n") || !strings.Contains(string(mcp.table), "[mcp_servers.\"demo.server\".tools.search]\noutput_token_limit = 1000\n") {
				t.Errorf("Codex table and native subtable missing:\n%s", mcp.table)
			}
		} else if mcp.container != "mcpServers" || len(mcp.table) != 0 {
			t.Errorf("%s did not render a standalone JSON MCP entry", mcp.target)
		}
	}
	skillPaths := map[string]string{"claude": ".claude/skills/guide", "codex": ".agents/skills/guide", "cursor": ".cursor/skills/guide"}
	for _, skill := range skills {
		if skill.path != skillPaths[skill.target] || len(skill.files) != 2 {
			t.Errorf("unexpected skill %s at %s with %d files", skill.target, skill.path, len(skill.files))
			continue
		}
		doc, ref := skill.files[0], skill.files[1]
		if doc.path != skill.path+"/SKILL.md" || !strings.Contains(string(doc.data), "Read the reference.") {
			t.Errorf("unexpected skill document %s: %s", doc.path, doc.data)
		}
		if ref.path != skill.path+"/references/.mcp.json" || string(ref.data) != assetText || ref.mode != info.Mode().Perm() {
			t.Errorf("unexpected captured asset %s, mode %o: %s", ref.path, ref.mode, ref.data)
		}
	}
	for _, root := range []string{".mcp.json", ".claude", ".codex", ".cursor", ".agents", ".agnostic-ai"} {
		if _, err := os.Lstat(root); !os.IsNotExist(err) {
			t.Errorf("capture changed %s: %v", root, err)
		}
	}
}

func TestRenderPackApply_ReportsSkippedKindsAndKeepsDisabledServersOff(t *testing.T) {
	testutil.TempCwd(t)
	pack := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindMCP, Name: "off", Meta: map[string]any{"command": "demo-mcp", "disabled": true}},
		{Kind: spec.KindHook, Name: "sample-hook"},
	})
	mcps, skills, skipped, err := renderPackApply(&config.Config{}, pack, []string{"claude", "codex", "grok"})
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 0 || len(mcps) != 1 || mcps[0].target != "codex" || !strings.Contains(string(mcps[0].value), `"enabled":false`) {
		t.Errorf("expected only the natively disabled Codex server, got %+v and %d skills", mcps, len(skills))
	}
	for _, want := range []struct{ target, name, reason string }{
		{"claude", "off", "disabled"},
		{"grok", "off", "no supported project MCP format"},
		{"claude", "sample-hook", "skips hook specs"},
		{"codex", "sample-hook", "skips hook specs"},
		{"grok", "sample-hook", "skips hook specs"},
	} {
		if !slices.ContainsFunc(skipped, func(skip packApplySkip) bool {
			return skip.target == want.target && skip.name == want.name && strings.Contains(skip.reason, want.reason)
		}) {
			t.Errorf("missing skip for %s %s (%s) in %+v", want.target, want.name, want.reason, skipped)
		}
	}
}

func TestRenderPackApply_UsesCopilotCLIStandaloneMCPFile(t *testing.T) {
	testutil.TempCwd(t)
	pack := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindMCP, Name: "demo", Meta: map[string]any{"command": "demo-mcp"}},
	})
	mcps, _, skipped, err := renderPackApply(&config.Config{}, pack, []string{"copilot"})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 0 || len(mcps) != 1 || mcps[0].path != ".github/mcp.json" || mcps[0].container != "mcpServers" {
		t.Errorf("expected only the standalone Copilot CLI entry, got %+v and skips %+v", mcps, skipped)
	}
}

func TestPackApplyJSONMCP_CanonicalizesTheCompleteValue(t *testing.T) {
	const raw = `{"mcpServers":{"demo.server":{"z":9007199254740993,"b":{"z":true,"a":[]},"a":"a"}}}`
	values, err := packApplyJSONMCP(".mcp.json", raw, "mcpServers")
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"a":"a","b":{"a":[],"z":true},"z":9007199254740993}`
	if got := string(values["demo.server"]); got != want {
		t.Errorf("canonical server = %s, want %s", got, want)
	}
}
