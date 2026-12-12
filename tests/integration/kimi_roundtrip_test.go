package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestKimiRoundTrip_NativeProject(t *testing.T) {
	binary := builtBinary(t)
	dir := testutil.TempCwd(t)
	for path, body := range map[string]string{
		"agnostic-ai.yaml":                       "version: 1\ntargets: [kimi]\noutputs:\n  kimi:\n    conf-file: profile/config.toml\n",
		".kimi-code/AGENTS.md":                   "# Project\n\nUse small changes.\n",
		"backend/.kimi-code/AGENTS.md":           "Return contextual errors.\n",
		".kimi-code/agents/reviewer.md":          "---\nname: reviewer\ndescription: Review patches\ntools: []\n---\nReview changes.\n",
		".kimi-code/skills/review/SKILL.md":      "---\nname: review\ndescription: Review patches\ndisableModelInvocation: true\n---\nRead reference.txt.\n",
		".kimi-code/skills/review/reference.txt": "Check errors.\n",
		".kimi-code/mcp.json":                    "{\"mcpServers\":{\"docs\":{\"transport\":\"sse\",\"url\":\"https://example.com/mcp\",\"enabled\":false,\"enabledTools\":[]}}}\n",
		"profile/config.toml":                    "default_model='existing-model'\n[[hooks]]\nevent='PreToolUse'\ncommand='check'\n",
	} {
		must(t, os.MkdirAll(filepath.Dir(path), 0755))
		must(t, os.WriteFile(path, []byte(body), 0644))
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run("import", "kimi")
	run("sync", "-t", "kimi")
	run("sync", "--check", "-t", "kimi")
	run("lint")
	for path, want := range map[string]string{".kimi-code/AGENTS.md": "Use small changes.", "backend/.kimi-code/AGENTS.md": "Return contextual errors.", ".kimi-code/agents/reviewer.md": "tools: []", ".kimi-code/skills/review/reference.txt": "Check errors.\n", ".kimi-code/skills/review/SKILL.md": "disableModelInvocation: true", ".kimi-code/mcp.json": "\"enabled\": false", "profile/config.toml": `event = "PreToolUse"`} {
		data, err := os.ReadFile(path)
		must(t, err)
		if !strings.Contains(string(data), want) {
			t.Errorf("%s missing %q: %s", path, want, data)
		}
	}
}

func TestKimiRoundTrip_PartialMCPOverride(t *testing.T) {
	binary := builtBinary(t)
	dir := testutil.TempCwd(t)
	for path, body := range map[string]string{
		"agnostic-ai.yaml":    "version: 1\ntargets: [kimi]\n",
		".kimi-code/mcp.json": "{\"mcpServers\":{\"docs\":{\"enabled\":false},\"search\":{\"deferred\":true,\"enabledTools\":[\"find\"]}}}\n",
	} {
		must(t, os.MkdirAll(filepath.Dir(path), 0755))
		must(t, os.WriteFile(path, []byte(body), 0644))
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	run("import", "kimi")
	run("sync", "-t", "kimi")
	run("sync", "--check", "-t", "kimi")
	data, err := os.ReadFile(".kimi-code/mcp.json")
	must(t, err)
	var doc struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	must(t, json.Unmarshal(data, &doc))
	if got := doc.Servers["docs"]; len(got) != 1 || got["enabled"] != false {
		t.Errorf("docs = %v, want only enabled: false\n%s", got, data)
	}
	if got := doc.Servers["search"]; len(got) != 2 || got["deferred"] != true || len(got["enabledTools"].([]any)) != 1 {
		t.Errorf("search = %v, want only deferred and enabledTools\n%s", got, data)
	}
}

func TestKimiImport_ReportsOnlyEditedSharedSkillCopies(t *testing.T) {
	dir := t.TempDir()
	testutil.RunGit(t, dir, "init", "-q")
	const skill = "---\nname: review\ndescription: Check the patch.\n---\n\nCheck errors.\n"
	const shared = ".agents/skills/review/SKILL.md"
	writeNativeProjectFixture(t, dir, map[string]string{
		"agnostic-ai.yaml":                            "version: 1\ntargets: [kimi, codex]\nbuiltins: []\n",
		".agnostic-ai/skills/review/SKILL.md":         skill,
		".agnostic-ai/skills/review/scripts/check.sh": "echo original\n",
	})
	runNativeProjectFixture(t, dir, "sync", "--gitignore", "off")
	assertContains(t, filepath.Join(dir, ".kimi-code/skills/review/SKILL.md"), "Check errors.")
	path := filepath.Join(dir, shared)
	generated := readFile(t, path)
	for _, args := range [][]string{{"import", "kimi", "--dry-run"}, {"import", "kimi"}} {
		if out := runNativeProjectFixture(t, dir, args...); strings.Contains(out, "skipped "+shared) {
			t.Errorf("%v reported a generated skill as a duplicate:\n%s", args, out)
		}
	}
	script := filepath.Join(dir, ".agents/skills/review/scripts/check.sh")
	original := readFile(t, script)
	must(t, os.WriteFile(script, []byte("echo edited\n"), 0o644))
	if out := runNativeProjectFixture(t, dir, "import", "kimi"); !strings.Contains(out, "skipped "+shared) {
		t.Errorf("missing duplicate warning for the edited script:\n%s", out)
	}
	must(t, os.WriteFile(script, []byte(original), 0o644))
	must(t, os.WriteFile(path, []byte(generated+"\nUser edit.\n"), 0o644))
	if out := runNativeProjectFixture(t, dir, "import", "kimi"); !strings.Contains(out, "skipped "+shared) {
		t.Errorf("missing duplicate warning for the edited skill:\n%s", out)
	}
	t.Run("linked folder with edited script", func(t *testing.T) {
		must(t, os.WriteFile(path, []byte(generated), 0o644))
		must(t, os.WriteFile(script, []byte("echo edited\n"), 0o644))
		folder := filepath.Dir(path)
		moved := filepath.Join(dir, "local-review")
		must(t, os.Rename(folder, moved))
		testutil.SymlinkOrSkip(t, moved, folder)
		if out := runNativeProjectFixture(t, dir, "import", "kimi"); !strings.Contains(out, "skipped "+shared) {
			t.Errorf("missing duplicate warning for the linked skill:\n%s", out)
		}
	})
}
