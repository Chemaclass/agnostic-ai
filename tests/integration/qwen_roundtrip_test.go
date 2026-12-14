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

func TestQwenNativeProject_BuiltBinaryImportSyncCheck(t *testing.T) {
	binary := builtBinary(t)
	dir := testutil.TempCwd(t)
	files := map[string]string{
		"agnostic-ai.yaml":                    "version: 1\ntargets: [qwen]\n",
		"QWEN.md":                             "# Project\n\nKeep changes small.\n",
		"backend/QWEN.md":                     "Use database transactions.\n",
		".qwen/agents/review.md":              "---\nname: review\ndescription: Review\ntools: [read_file, unknown_restriction]\n---\nReview the change.\n",
		".qwen/skills/check/SKILL.md":         "---\nname: check\ndescription: Check\nuser-invocable: false\n---\nRun scripts/check.sh.\n",
		".qwen/skills/check/scripts/check.sh": "#!/bin/sh\necho checked\n",
		".qwen/commands/git/commit.md":        "---\ndescription: Commit\n---\nCommit {{args}}\n",
		".qwen/settings.json":                 `{"custom":{"keep":true},"model":{"name":"custom-model","reasoningEffort":"high","temperature":0.2},"mcpServers":{"http":{"httpUrl":"https://example.test/mcp"},"sse":{"url":"https://example.test/events"},"local":{"command":"runner"}},"hooks":{"enabled":true,"PreToolUse":[{"hooks":[{"type":"command","command":"echo checked","timeout":7}]}]}}`,
		".qwenignore":                         ".env\n",
	}
	for path, body := range files {
		out := filepath.Join(dir, path)
		must(t, os.MkdirAll(filepath.Dir(out), 0755))
		must(t, os.WriteFile(out, []byte(body), 0644))
	}
	for _, args := range [][]string{{"import", "qwen"}, {"sync"}, {"lint"}, {"sync", "--check"}} {
		command := exec.Command(binary, args...)
		command.Dir = dir
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, output)
		}
	}
	for path, want := range map[string]string{"QWEN.md": "Keep changes small.", "backend/QWEN.md": "Use database transactions.", ".qwen/agents/review.md": "unknown_restriction", ".qwen/skills/check/SKILL.md": "user-invocable: false", ".qwen/skills/check/scripts/check.sh": "echo checked", ".qwen/commands/git/commit.md": "Commit {{args}}", ".qwenignore": ".env"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s missing %q: %s", path, want, data)
		}
	}
	data, err := os.ReadFile(".qwen/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var native map[string]any
	if err := json.Unmarshal(data, &native); err != nil {
		t.Fatal(err)
	}
	model, _ := native["model"].(map[string]any)
	if model["reasoningEffort"] != "high" {
		t.Errorf("native effort lost: %s", data)
	}
	imported, err := os.ReadFile(".agnostic-ai/settings/qwen.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(imported), "effort: high") {
		t.Errorf("portable effort absent: %s", imported)
	}
	servers := native["mcpServers"].(map[string]any)
	if servers["http"].(map[string]any)["httpUrl"] != "https://example.test/mcp" || servers["sse"].(map[string]any)["url"] != "https://example.test/events" {
		t.Errorf("native transports: %s", data)
	}
	handler := native["hooks"].(map[string]any)["PreToolUse"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if handler["timeout"] != float64(7) || native["custom"] == nil {
		t.Errorf("native hook/settings: %s", data)
	}
}

func TestQwenImport_KeepsDisabledHooksAcrossFreshSync(t *testing.T) {
	binary := builtBinary(t)
	dir := testutil.TempCwd(t)
	must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [qwen]\nbuiltins: []\n"), 0644))
	must(t, os.MkdirAll(filepath.Join(dir, ".qwen"), 0755))
	native := `{"hooks":{"disabled":["lint-hook"],"PreToolUse":[{"matcher":"run_shell_command","hooks":[{"type":"command","name":"lint-hook","command":"echo lint"}]}]}}`
	must(t, os.WriteFile(filepath.Join(dir, ".qwen/settings.json"), []byte(native), 0644))
	run := func(args ...string) {
		t.Helper()
		command := exec.Command(binary, args...)
		command.Dir = dir
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, output)
		}
	}
	run("import", "qwen")
	imported, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/settings/qwen.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(imported), "disabled:") || !strings.Contains(string(imported), "lint-hook") || strings.Contains(string(imported), "PreToolUse") {
		t.Errorf("settings spec should hold hooks.disabled and no event list: %s", imported)
	}
	must(t, os.Remove(filepath.Join(dir, ".qwen/settings.json")))
	run("sync")
	data, err := os.ReadFile(filepath.Join(dir, ".qwen/settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var regenerated struct {
		Hooks map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal(data, &regenerated); err != nil {
		t.Fatal(err)
	}
	disabled, _ := regenerated.Hooks["disabled"].([]any)
	if len(disabled) != 1 || disabled[0] != "lint-hook" {
		t.Errorf("hooks.disabled lost: %s", data)
	}
	if regenerated.Hooks["PreToolUse"] == nil {
		t.Errorf("hook event list lost: %s", data)
	}
}

func TestQwenImport_HooksConfigKeysAreNotEvents(t *testing.T) {
	binary := builtBinary(t)
	dir := testutil.TempCwd(t)
	must(t, os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [qwen]\nbuiltins: []\n"), 0644))
	must(t, os.MkdirAll(filepath.Join(dir, ".qwen"), 0755))
	native := `{"hooks":{"enabled":["a"],"notifications":["b"],"disabled":[{"matcher":"x","hooks":[{"type":"command","command":"echo x"}]}]}}`
	must(t, os.WriteFile(filepath.Join(dir, ".qwen/settings.json"), []byte(native), 0644))
	command := exec.Command(binary, "import", "qwen")
	command.Dir = dir
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("import: %v\n%s", err, output)
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, ".agnostic-ai/hooks/*")); len(entries) != 0 {
		t.Errorf("config keys imported as hook specs: %v", entries)
	}
	imported, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/settings/qwen.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"enabled:", "disabled:", "notifications:"} {
		if !strings.Contains(string(imported), key) {
			t.Errorf("settings spec missing %s: %s", key, imported)
		}
	}
}
