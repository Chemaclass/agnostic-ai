package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Sync writes a copied hook script as ./.crush/hooks/<name> so Crush runs
// it as a script (#1695). Import does not copy that script back, so it
// keeps the ./ and the command still runs after a round trip; the older
// form without ./ also reads back as written.
func TestImportCrushHooks_KeepsScriptPathsAsWritten(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"PreToolUse":[`+
		`{"name":"synced","command":"export AGNOSTIC_AI_TARGET=crush; ./.crush/hooks/guard.sh --fast"},`+
		`{"name":"older","command":"export AGNOSTIC_AI_TARGET=crush; .crush/hooks/guard.sh"},`+
		`{"name":"own","command":"./x.sh"},`+
		`{"name":"unicode","command":"./.crush/hooks/prüfen.sh"},`+
		`{"name":"operator","command":"./.crush/hooks/guard.sh&&true"}]}}`)
	hooksDir := filepath.Join(dir, ".agnostic-ai", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := importCrushHooks(dir, hooksDir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"synced":   "command: ./.crush/hooks/guard.sh --fast",
		"older":    "command: .crush/hooks/guard.sh",
		"own":      "command: ./x.sh",
		"unicode":  "command: ./.crush/hooks/prüfen.sh",
		"operator": "command: ./.crush/hooks/guard.sh&&true",
	} {
		if got := readFile(t, filepath.Join(hooksDir, name+".yaml")); !strings.Contains(got, want+"\n") {
			t.Errorf("%s: want %q in:\n%s", name, want, got)
		}
	}
}

func TestImportCrushHooks_KeepsOnErrorOnPreToolUse(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"PreToolUse":[`+
		`{"name":"guard","command":"./guard.sh","on_error":"deny"},`+
		`{"name":"typo","command":"./typo.sh","on_error":"Deny"}],`+
		`"PostToolUse":[{"name":"after","command":"./after.sh","on_error":"deny"}]}}`)
	hooksDir := filepath.Join(dir, ".agnostic-ai", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := importCrushHooks(dir, hooksDir); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(hooksDir, "guard.yaml")); !strings.Contains(got, "on_error: deny") {
		t.Errorf("guard: want x-crush.on_error: deny in:\n%s", got)
	}
	for _, name := range []string{"typo", "after"} {
		if got := readFile(t, filepath.Join(hooksDir, name+".yaml")); strings.Contains(got, "on_error") {
			t.Errorf("%s: on_error must be dropped:\n%s", name, got)
		}
	}
	if _, err := importCrushHooks(dir, hooksDir); err != nil {
		t.Fatalf("second import must match its own output: %v", err)
	}
}
