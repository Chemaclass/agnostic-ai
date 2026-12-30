package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncUser_VibeAddsPromptToAnOwnedServerAndKeepsHandWrittenOnes(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := filepath.Join(home, "vibe")
	t.Setenv("VIBE_HOME", root)
	config := filepath.Join(root, "config.toml")
	mine := "[[mcp_servers]]\nname = \"mine\"\ntransport = \"stdio\"\ncommand = \"mine\"\n"
	writeFile(t, config, mine)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, "name: docs\ncommand: node\n")
	if _, warnings, err := runUserAgentTest("--only", "vibe"); err != nil {
		t.Fatalf("sync without prompt: %v %s", err, warnings)
	}
	writeFile(t, spec, "name: docs\ncommand: node\ndescription: Search the docs.\n")
	if _, warnings, err := runUserAgentTest("--only", "vibe"); err != nil {
		t.Fatalf("sync with prompt: %v %s", err, warnings)
	}
	got := readFile(t, config)
	if !strings.Contains(got, `prompt = "Search the docs."`) || strings.Count(got, `name = "docs"`) != 1 {
		t.Errorf("owned server not updated: %s", got)
	}
	if !strings.HasPrefix(got, mine) || strings.Count(got, "prompt") != 1 {
		t.Errorf("hand-written server changed: %s", got)
	}
}

func TestSyncUser_VibeDoesNotTakeOverAHandWrittenServerThatLacksThePrompt(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := filepath.Join(home, "vibe")
	t.Setenv("VIBE_HOME", root)
	config := filepath.Join(root, "config.toml")
	mine := "[[mcp_servers]]\nname = \"docs\"\ntransport = \"stdio\"\ncommand = \"node\"\n"
	writeFile(t, config, mine)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), "name: docs\ncommand: node\ndescription: Search the docs.\n")
	if _, _, err := runUserAgentTest("--only", "vibe"); err == nil {
		t.Error("sync took over a hand-written server")
	}
	if got := readFile(t, config); got != mine {
		t.Errorf("hand-written server changed: %s", got)
	}
}

func TestImportUser_VibeReadsPromptAsDescription(t *testing.T) {
	home, source := userAgentTestHome(t)
	root := filepath.Join(home, "vibe")
	t.Setenv("VIBE_HOME", root)
	config := filepath.Join(root, "config.toml")
	before := "[[mcp_servers]]\nname = 'docs'\ntransport = 'stdio'\ncommand = 'node'\nprompt = 'Search the docs.'\n"
	writeFile(t, config, before)
	if _, warnings, err := runImportUserTest("vibe"); err != nil {
		t.Fatalf("import: %v %s", err, warnings)
	}
	spec := readFile(t, filepath.Join(source, "mcps", "docs.yaml"))
	if !strings.Contains(spec, "description: Search the docs.") || strings.Contains(spec, "prompt") {
		t.Errorf("spec = %s", spec)
	}
	for range 2 {
		if _, warnings, err := runUserAgentTest("--only", "vibe"); err != nil {
			t.Fatalf("sync: %v %s", err, warnings)
		}
		if got := readFile(t, config); got != before {
			t.Errorf("config changed: %s", got)
		}
	}
}
