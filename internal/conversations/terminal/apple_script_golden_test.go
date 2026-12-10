package terminal

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAppleScriptArgv_Golden(t *testing.T) {
	const (
		tty     = "/dev/ttys004"
		title   = `Review "tab names"`
		command = `cd '/tmp/project with spaces' && printf '%s\n' "ready"`
		text    = "Review \"tab names\"\nCheck the fixtures."
	)
	calls := map[string][]string{"Terminal/new window": newTerminalArgs(command)}
	for _, app := range []string{"Terminal", "Ghostty", "iTerm"} {
		calls[app+"/focus"] = focusTabArgs(app, tty)
		calls[app+"/title"] = titleTabArgs(app, tty, title)
		calls[app+"/new tab"] = runInNewTabArgs(app, command)
		calls[app+"/type and check clipboard"] = typeInTabArgs(app, tty, text, false)
		calls[app+"/type and set clipboard"] = typeInTabArgs(app, tty, text, true)
	}
	read, ok := tabNameReadArgs("Ghostty")
	if !ok {
		t.Fatal("Ghostty has no AppleScript tab name reader")
	}
	calls["Ghostty/read tab names"] = read

	var got bytes.Buffer
	encoder := json.NewEncoder(&got)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(calls); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "applescript_argv.golden.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("AppleScript argv differs from %s. Run UPDATE_GOLDEN=1 go test ./internal/conversations/terminal -run '^%s$' from the repository root to review the change", path, t.Name())
	}
}
