package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A re-import keeps the overlay an earlier import wrote when the tool file
// still matches the last sync. One that holds a credential is not kept:
// import stops, and --overwrite writes it without the credential.
func TestImport_RestoredCodexOverlayLeavesOutCredentials(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/overlays/codex.config.toml", "model = \"gpt-6-luna\"\n\n[shell_environment_policy]\nset = { GITHUB_TOKEN = \"ghp_RESTOREDSECRET0123456\", NODE_ENV = \"production\" }\n")
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	if _, err := runCLI(t, "import", "codex"); errs.CodeOf(err) != errs.CodeImportWouldReplace {
		t.Fatalf("import codex = %v, want AAI-203 instead of keeping the credential", err)
	}
	if out, err := runCLI(t, "import", "codex", "--overwrite"); err != nil {
		t.Fatalf("import codex --overwrite: %v\n%s", err, out)
	}

	got := readFile(t, ".agnostic-ai/overlays/codex.config.toml")
	if strings.Contains(got, "RESTOREDSECRET") || !strings.Contains(got, "production") || !strings.Contains(got, "gpt-6-luna") {
		t.Errorf("restored overlay = %q, want the token out and the rest kept", got)
	}
}

func TestImport_RestoredClaudeOverlayLeavesOutCredentials(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/overlays/claude.settings.json", "{\n  \"env\": {\n    \"ANTHROPIC_AUTH_TOKEN\": \"sk-ant-api03-RESTOREDCLAUDE99\",\n    \"DISABLE_TELEMETRY\": \"1\"\n  },\n  \"model\": \"opus\"\n}\n")
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	if _, err := runCLI(t, "import", "claude"); errs.CodeOf(err) != errs.CodeImportWouldReplace {
		t.Fatalf("import claude = %v, want AAI-203 instead of keeping the credential", err)
	}
	if out, err := runCLI(t, "import", "claude", "--overwrite"); err != nil {
		t.Fatalf("import claude --overwrite: %v\n%s", err, out)
	}

	got := readFile(t, ".agnostic-ai/overlays/claude.settings.json")
	if strings.Contains(got, "RESTOREDCLAUDE") || !strings.Contains(got, "DISABLE_TELEMETRY") || !strings.Contains(got, "opus") {
		t.Errorf("restored overlay = %q, want the token out and the rest kept", got)
	}
}
