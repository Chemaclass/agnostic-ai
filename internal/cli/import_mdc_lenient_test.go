package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Claude Code reads `description: Use when: asked` as text. Copied as
// written it made a spec that stopped sync and every later import.
func TestImportClaude_QuotesFrontmatterYAMLRefuses(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".claude/agents/quotes.md", "---\nname: quotes\ndescription: Use when: the user says \"hi\"\n---\nagent body\n")
	writeFile(t, ".claude/commands/dash.md", "---\ndescription: - leading dash\n---\ncommand body\n")
	writeFile(t, ".claude/rules/fine.md", "---\npaths: \"**/*.go\"\n---\nrule body\n")
	execCLI(t, "import", "claude")
	execCLI(t, "lint")
	execCLI(t, "sync")
	if got := readFile(t, ".claude/agents/quotes.md"); !strings.Contains(got, `Use when: the user says`) || !strings.Contains(got, "agent body") {
		t.Errorf("the agent lost its description or body:\n%s", got)
	}
	if got := readFile(t, ".agnostic-ai/rules/fine.md"); got != "---\npaths: \"**/*.go\"\n---\nrule body\n" {
		t.Errorf("a valid file was rewritten:\n%s", got)
	}
}
