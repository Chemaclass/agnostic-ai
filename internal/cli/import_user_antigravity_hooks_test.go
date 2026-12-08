package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportUser_AntigravityNamedHooksRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [antigravity]\n")
	path := filepath.Join(home, ".gemini", "config", "hooks.json")
	original := `{
  "check": { "enabled": true, "PreToolUse": [{"matcher": "run_command", "hooks": [{"command": "echo check", "timeout": 30}]}] },
  "reminder": { "enabled": false, "PreInvocation": [{"type":"command","command":"echo remind"}] },
  "multiple": { "SessionStart": [{"command":"echo start"}], "Stop": [{"command":"echo done"}] },
  "private": { "Stop": [{"command":"API_KEY=secret-value echo done"}] }
}
`
	writeFile(t, path, original)
	if _, warnings, err := runImportUserTest("antigravity"); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	} else if !strings.Contains(warnings, "multiple") || !strings.Contains(warnings, "private") || strings.Contains(warnings, "secret-value") {
		t.Errorf("warnings = %q", warnings)
	}
	specs := filepath.Join(source, "hooks")
	for name, fields := range map[string][]string{
		"check":    {"target: antigravity", "event: PreToolUse", "matcher: run_command", "command: echo check"},
		"reminder": {"target: antigravity", "event: PreInvocation", "disabled: true", "command: echo remind"},
	} {
		got := readFile(t, filepath.Join(specs, name+".yaml"))
		for _, field := range fields {
			if !strings.Contains(got, field) {
				t.Errorf("%s = %q, want %q", name, got, field)
			}
		}
	}
	for _, name := range []string{"multiple", "private"} {
		if _, err := os.Stat(filepath.Join(specs, name+".yaml")); !os.IsNotExist(err) {
			t.Errorf("%s should remain in the native file only: %v", name, err)
		}
	}
	if _, _, err := runUserAgentTest(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runUserAgentTest("--check"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("round trip changed the native file: %q, want %q", got, original)
	}
	for _, cmd := range []string{"lint", "validate"} {
		if out, _, err := runUserCheck(cmd); err != nil {
			t.Errorf("%s: %v\n%s", cmd, err, out)
		}
	}
}
