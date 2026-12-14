package cli

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Deleting a field the target does write is a deliberate removal, so the
// spec loses it instead of resurrecting the old value on the next sync.
func TestImport_DeletingAFieldTheTargetWritesRemovesItFromTheSpec(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [qoder]\n")
	writeFile(t, ".agnostic-ai/agents/rev.md", "---\nname: rev\ndescription: d\nmodel: sonnet\neffort: high\n---\n\nbody\n")

	execCLI(t, "sync")
	writeFile(t, ".qoder/agents/rev.md", "---\nname: rev\ndescription: d\neffort: high\n---\n\nbody\n")
	execCLI(t, "import", "qoder")

	got := readFile(t, ".agnostic-ai/agents/rev.md")
	if strings.Contains(got, "model:") {
		t.Errorf("import restored a model the user deleted in the native agent:\n%s", got)
	}
	if !strings.Contains(got, "effort:") {
		t.Errorf("effort is not a qoder agent field and should have stayed:\n%s", got)
	}
}

// Claude rules keep a plain overwrite: removing `paths` to make a rule
// always-on has to reach the spec, or the next sync re-narrows it (#429).
func TestImportFromClaude_RemovingRulePathsUnscopesTheSpec(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/rules/go-style.md", "---\nname: go-style\ndescription: d\npaths: src/**\n---\n\nbody\n")

	execCLI(t, "sync")
	writeFile(t, ".claude/rules/go-style.md", "---\nname: go-style\ndescription: d\n---\n\nbody\n")
	execCLI(t, "import", "claude")

	if got := readFile(t, ".agnostic-ai/rules/go-style.md"); strings.Contains(got, "paths:") {
		t.Errorf("import restored the scope the user removed:\n%s", got)
	}
}

// A chatmode carries description, tools and model, so an agent's
// portable-only keys survive an import from that surface.
func TestImportFromCopilot_ChatmodeKeepsPortableOnlyAgentFields(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [copilot]\n")
	writeFile(t, ".agnostic-ai/agents/rev.md", "---\nname: rev\ndescription: old\neffort: high\nmemory: project\n---\n\nold body\n")
	writeFile(t, ".github/chatmodes/rev.chatmode.md", "---\ndescription: new\ntools: [Read]\n---\n\nnew body\n")

	execCLI(t, "import", "copilot", "--overwrite")

	got := readFile(t, ".agnostic-ai/agents/rev.md")
	for _, key := range []string{"effort:", "memory:"} {
		if !strings.Contains(got, key) {
			t.Errorf("%s dropped by the chatmode import:\n%s", key, got)
		}
	}
	if !strings.Contains(got, "description: new") {
		t.Errorf("the chatmode description did not win:\n%s", got)
	}
}
