package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncUser_TraeCommands(t *testing.T) {
	home, source := userAgentTestHome(t)
	specPath := filepath.Join(source, "commands", "ship.md")
	writeFile(t, specPath, "---\ndescription: Ship the change\n---\nRun the release checklist.\n")
	mine := filepath.Join(home, ".trae", "commands", "mine.md")
	writeFile(t, mine, "my own command\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".trae", "commands", "ship.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: ship", "description: Ship the change", "Run the release checklist."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("command file lacks %q:\n%s", want, data)
		}
	}
	if _, _, err := runUserAgentTest("--only", "trae", "--check"); err != nil {
		t.Errorf("second run reports a change: %v", err)
	}
	if err := os.Remove(specPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--only", "trae"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("removing the spec left %s: %v", file, err)
	}
	if got, _ := os.ReadFile(mine); string(got) != "my own command\n" {
		t.Errorf("hand-written command changed: %q", got)
	}
}

func TestSyncUser_TraeCommandsStopOnHandWrittenFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "commands", "ship.md"), "---\ndescription: Ship\n---\nGo.\n")
	mine := filepath.Join(home, ".trae", "commands", "ship.md")
	writeFile(t, mine, "hand written\n")
	if _, _, err := runUserAgentTest("--only", "trae"); err == nil {
		t.Fatal("sync overwrote a hand-written command")
	}
	if got, _ := os.ReadFile(mine); string(got) != "hand written\n" {
		t.Errorf("hand-written command changed: %q", got)
	}
}
