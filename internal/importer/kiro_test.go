package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportKiroAgent_PreservesDisplayNameSeparatelyFromPath(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "safe-id.md"), "---\nname: Display Name\ndescription: Reviews code.\n---\n\nReview changes.\n")
	dst := filepath.Join(dir, ".agnostic-ai/agents")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	count, err := newDefaultImportTestImporter().importKiroAgents(dir, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	got := readFile(t, filepath.Join(dst, "safe-id.md"))
	for _, want := range []string{"x-kiro:", "name: Display Name", "description: Reviews code.", "Review changes."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in imported agent:\n%s", want, got)
		}
	}
	if strings.HasPrefix(got, "---\nname: Display Name") {
		t.Errorf("display name replaced the canonical filename identity:\n%s", got)
	}
}

func TestImportFromKiro_PreservesPromptTemplatesInConfiguredCommandsSource(t *testing.T) {
	for _, layout := range []string{"default", "relative", "absolute"} {
		t.Run(layout, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			src := rootSources()
			switch layout {
			case "relative":
				src.Commands = "portable/prompts"
			case "absolute":
				src.Commands = filepath.Join(t.TempDir(), "prompts")
			}
			const body = "# Review\n\nReview ${1} with ${10}; full input: $ARGUMENTS or ${@}.\n"
			writeFile(t, filepath.Join(dir, ".kiro/prompts/review.md"), body)
			writeFile(t, filepath.Join(dir, ".kiro/prompts/notes.txt"), "not a command\n")
			writeFile(t, filepath.Join(dir, ".kiro/prompts/nested/ignored.md"), "not a top-level command\n")

			if err := importFromKiro(dir, &config.Config{Sources: src}); err != nil {
				t.Fatal(err)
			}
			dst := importSourcePath(dir, src.Commands)
			got := readFile(t, filepath.Join(dst, "review.md"))
			if got != body {
				t.Errorf("prompt templates changed on import:\ngot:\n%s\nwant:\n%s", got, body)
			}
			entries, err := os.ReadDir(dst)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Errorf("imported %d entries, want only review.md", len(entries))
			}
		})
	}
}

func TestImportFromKiro_MissingPromptsDirectoryImportsNoCommands(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	if err := importFromKiro(dir, &config.Config{Sources: rootSources()}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "commands"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("missing prompts directory imported %d commands", len(entries))
	}
}

func TestImportFromKiro_LeadingYAMLRemainsLiteralPromptBody(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	src := rootSources()
	const body = "---\nname: other\n---\nReview $ARGUMENTS.\n"
	writeFile(t, filepath.Join(dir, ".kiro/prompts/review.md"), body)
	if err := importFromKiro(dir, &config.Config{Sources: src}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, src.Commands, "review.md")); err != nil {
		t.Fatalf("missing filename-based command source: %v", err)
	}
	bundle, err := spec.LoadLayered([]spec.Layer{{Root: dir, Sources: src}})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Commands) != 1 {
		t.Fatalf("imported %d commands, want 1", len(bundle.Commands))
	}
	command := bundle.Commands[0]
	if command.Name != "review" {
		t.Errorf("literal YAML changed command identity: got %q, want review", command.Name)
	}
	if command.Body != body {
		t.Errorf("literal YAML was consumed as portable frontmatter:\ngot:\n%s\nwant:\n%s", command.Body, body)
	}
}

func TestImportFromKiro_GeneratedPromptsPreserveLeadingBlankLines(t *testing.T) {
	for _, tc := range []struct {
		name, leading string
	}{
		{"none", ""},
		{"one", "\n"},
		{"three", "\n\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			src := rootSources()
			body := tc.leading + "# Review\nReview $ARGUMENTS.\n"
			generated := header.Line(header.FormatMarkdown) + "\n" + body
			writeFile(t, filepath.Join(dir, ".kiro/prompts/review.md"), generated)
			if err := importFromKiro(dir, &config.Config{Sources: src}); err != nil {
				t.Fatal(err)
			}
			got := readFile(t, filepath.Join(dir, src.Commands, "review.md"))
			if got != body {
				t.Errorf("import changed leading body blank lines: got %q, want %q", got, body)
			}
			bundle, err := spec.LoadLayered([]spec.Layer{{Root: dir, Sources: src}})
			if err != nil {
				t.Fatal(err)
			}
			if len(bundle.Commands) != 1 {
				t.Fatalf("imported %d commands, want 1", len(bundle.Commands))
			}
			if bundle.Commands[0].Body != body {
				t.Errorf("portable command lost leading body blank lines: got %q, want %q", bundle.Commands[0].Body, body)
			}
		})
	}
}

func kiroAgentsDst(t *testing.T, dir string) string {
	t.Helper()
	dst := filepath.Join(dir, ".agnostic-ai/agents")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestImportKiroAgents_ImportsNestedAgentUnderHyphenatedName(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team", "planner.md"), "---\ndescription: Plans.\n---\n\nPlan.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "a", "b", "c.md"), "---\ndescription: Deep.\n---\n\nDeep body.\n")
	dst := kiroAgentsDst(t, dir)
	log, importOut := newImportTestOutput()
	count, err := newImporterForTest(importOut).importKiroAgents(dir, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
	if got := readFile(t, filepath.Join(dst, "team-planner.md")); !strings.Contains(got, "Plan.") || !strings.Contains(got, "description: Plans.") {
		t.Errorf("nested agent not imported:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dst, "a-b-c.md")); !strings.Contains(got, "Deep body.") {
		t.Errorf("deeply nested agent not imported:\n%s", got)
	}
	want := "note: imported .kiro/agents/team/planner.md as spec agent team-planner; sync writes .kiro/agents/team-planner.md, so remove the original"
	if !strings.Contains(log.String(), want) {
		t.Errorf("missing %q in output:\n%s", want, log.String())
	}
}

func TestImportKiroAgents_ImportsJSONProfile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "reviewer.json"), `{
  "name": "Code Reviewer",
  "description": "Reviews code.",
  "model": "claude-sonnet-4.6",
  "tools": ["read", "shell"],
  "includeMcpJson": true,
  "prompt": "Review changes.\nBe brief."
}
`)
	dst := kiroAgentsDst(t, dir)
	log, importOut := newImportTestOutput()
	count, err := newImporterForTest(importOut).importKiroAgents(dir, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	got := readFile(t, filepath.Join(dst, "reviewer.md"))
	for _, want := range []string{"description: Reviews code.", "model: claude-sonnet-4.6", "x-kiro:", "name: Code Reviewer", "includeMcpJson: true", "Review changes.\nBe brief."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in imported agent:\n%s", want, got)
		}
	}
	if strings.Contains(got, "prompt:") {
		t.Errorf("prompt key stayed in frontmatter:\n%s", got)
	}
	if !strings.Contains(log.String(), "note: imported .kiro/agents/reviewer.json as spec agent reviewer") {
		t.Errorf("missing remove-original note:\n%s", log.String())
	}
}

func TestImportKiroAgents_JSONMatchesMarkdownMapping(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "viajson.json"), `{"name":"X","description":"D.","tools":["read"],"prompt":"Body."}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "viamd.md"), "---\nname: X\ndescription: D.\ntools:\n  - read\n---\n\nBody.\n")
	dst := kiroAgentsDst(t, dir)
	if _, err := newDefaultImportTestImporter().importKiroAgents(dir, dst, nil); err != nil {
		t.Fatal(err)
	}
	if a, b := readFile(t, filepath.Join(dst, "viajson.md")), readFile(t, filepath.Join(dst, "viamd.md")); a != b {
		t.Errorf("JSON and Markdown imports differ:\n%s\n---\n%s", a, b)
	}
}

func TestImportKiroAgents_NonObjectJSONIsSkippedWithANote(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "bad.json"), "[1, 2]\n")
	log, importOut := newImportTestOutput()
	count, err := newImporterForTest(importOut).importKiroAgents(dir, kiroAgentsDst(t, dir), nil)
	if err != nil || count != 0 {
		t.Fatalf("count = %d, err = %v, want a skip", count, err)
	}
	if !strings.Contains(log.String(), "note: skipped .kiro/agents/bad.json:") {
		t.Errorf("missing skip note:\n%s", log.String())
	}
}

func TestImportKiroAgents_ReportsNameClashesWithoutOverwriting(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team-planner.md"), "---\ndescription: Top.\n---\n\nTop body.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team", "planner.md"), "---\ndescription: Nested.\n---\n\nNested body.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "a.md"), "---\ndescription: MD.\n---\n\nMD body.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "a.json"), `{"description":"JSON.","prompt":"JSON body."}`)
	dst := kiroAgentsDst(t, dir)
	log, importOut := newImportTestOutput()
	count, err := newImporterForTest(importOut).importKiroAgents(dir, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
	if got := readFile(t, filepath.Join(dst, "team-planner.md")); !strings.Contains(got, "Top body.") {
		t.Errorf("nested agent overwrote the top-level one:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dst, "a.md")); !strings.Contains(got, "MD body.") {
		t.Errorf("JSON agent overwrote the Markdown one:\n%s", got)
	}
	for _, want := range []string{
		"note: skipped .kiro/agents/team/planner.md: spec agent team-planner already imported from .kiro/agents/team-planner.md",
		"note: skipped .kiro/agents/a.json: spec agent a already imported from .kiro/agents/a.md",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("missing %q in output:\n%s", want, log.String())
		}
	}
}

func TestImportKiroAgents_ReadsFileURIPrompt(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team", "aws.json"), `{"description":"AWS.","prompt":"file://./prompts/aws.md"}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team", "prompts", "aws.md"), "You know AWS.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "top.json"), `{"description":"Top.","prompt":"file://../../shared/top.md"}`)
	writeFile(t, filepath.Join(dir, "shared", "top.md"), "Shared prompt.\n")
	dst := kiroAgentsDst(t, dir)
	if _, err := newDefaultImportTestImporter().importKiroAgents(dir, dst, nil); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "team-aws.md")); !strings.Contains(got, "You know AWS.") || strings.Contains(got, "file://") {
		t.Errorf("file prompt not inlined:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dst, "top.md")); !strings.Contains(got, "Shared prompt.") {
		t.Errorf("prompt above the agents folder not inlined:\n%s", got)
	}
}

func TestImportKiroAgents_SkipsProfileWithUnusablePrompt(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project")
	writeFile(t, filepath.Join(root, "outside.md"), "Secret.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "missing.json"), `{"prompt":"file://./nope.md"}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "escape.json"), `{"prompt":"file://../../../outside.md"}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "arr.json"), `{"prompt":["a","b"]}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "obj.json"), `{"prompt":{"a":1}}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "good.md"), "---\ndescription: G.\n---\n\nBody.\n")
	dst := kiroAgentsDst(t, dir)
	log, importOut := newImportTestOutput()
	count, err := newImporterForTest(importOut).importKiroAgents(dir, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("count = %d, want 1", count)
	}
	for _, name := range []string{"missing", "escape", "arr", "obj"} {
		if _, err := os.Stat(filepath.Join(dst, name+".md")); err == nil {
			t.Errorf("%s was imported", name)
		}
		if !strings.Contains(log.String(), "note: skipped .kiro/agents/"+name+".json:") {
			t.Errorf("no skip note for %s:\n%s", name, log.String())
		}
	}
}

func TestImportKiroAgents_NullPromptIsEmptyBody(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "n.json"), `{"description":"N.","prompt":null}`)
	dst := kiroAgentsDst(t, dir)
	if _, err := newDefaultImportTestImporter().importKiroAgents(dir, dst, nil); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "n.md")); strings.Contains(got, "null") {
		t.Errorf("null prompt became text:\n%s", got)
	}
}

func TestImportKiroAgents_EscapedSlashAndBrokenJSON(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "a-first.md"), "---\ndescription: F.\n---\n\nFirst.\n")
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "slash.json"), `{"description":"See https:\/\/example.test\/docs","prompt":"Go."}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "broken.json"), `{"description": `)
	dst := kiroAgentsDst(t, dir)
	log, importOut := newImportTestOutput()
	count, err := newImporterForTest(importOut).importKiroAgents(dir, dst, nil)
	if err != nil {
		t.Fatalf("one bad profile aborted import: %v", err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
	if got := readFile(t, filepath.Join(dst, "slash.md")); !strings.Contains(got, "https://example.test/docs") {
		t.Errorf("escaped slash not decoded:\n%s", got)
	}
	if !strings.Contains(log.String(), "note: skipped .kiro/agents/broken.json:") {
		t.Errorf("no note for broken JSON:\n%s", log.String())
	}
}

func TestImportKiroAgents_NestedMarkdownBeatsNestedJSON(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team", "planner.json"), `{"prompt":"JSON body."}`)
	writeFile(t, filepath.Join(dir, kiroAgentsDir, "team", "planner.md"), "---\ndescription: M.\n---\n\nMD body.\n")
	dst := kiroAgentsDst(t, dir)
	if _, err := newDefaultImportTestImporter().importKiroAgents(dir, dst, nil); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dst, "team-planner.md")); !strings.Contains(got, "MD body.") {
		t.Errorf("nested JSON won:\n%s", got)
	}
}

func TestImportFromKiro_MovesRequestTimeoutUnderNative(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	src := rootSources()
	writeFile(t, filepath.Join(dir, ".kiro/settings/mcp.json"),
		`{"mcpServers": {"db": {"command": "db-mcp", "requestTimeout": 600000}}}`)

	if err := importFromKiro(dir, &config.Config{Sources: src}); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, filepath.Join(importSourcePath(dir, src.MCPs), "db.yaml"))
	if !strings.Contains(got, "x-kiro:") || !strings.Contains(got, "requestTimeout: 600000") {
		t.Errorf("requestTimeout not under x-kiro:\n%s", got)
	}
	if strings.Contains(got, "\nrequestTimeout") {
		t.Errorf("top-level requestTimeout kept:\n%s", got)
	}
}
