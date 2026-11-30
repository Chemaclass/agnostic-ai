package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func setupGraphFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `version: 1
sources:
  agents: agents
  skills: skills
  rules: rules
  hooks: hooks
  mcps: mcps
targets:
  - claude
  - cursor
`
	mustWrite := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(dir, "agnostic-ai.yaml"), cfg)
	mustWrite(filepath.Join(dir, "rules", "no-console-log.md"), `---
name: no-console-log
description: No console.log in shipped code.
---

Body.
`)
	mustWrite(filepath.Join(dir, "rules", "other.md"), `---
name: other
description: Sibling rule.
---

Body.
`)
	mustWrite(filepath.Join(dir, "agents", "code-reviewer.md"), `---
name: code-reviewer
description: Reviews diffs.
---

Body.
`)
	return dir
}

func setupEmptyGraphFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `version: 1
sources:
  agents: agents
  skills: skills
  rules: rules
  hooks: hooks
  mcps: mcps
targets:
  - claude
  - cursor
`
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runGraph(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs(append([]string{"graph"}, args...))
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestGraph_CodexRuleEdgeToAgentsMd(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\nsources:\n  rules: rules\ntargets:\n  - codex\n")
	mustWrite(filepath.Join(dir, "rules", "no-console-log.md"), "---\nname: no-console-log\ndescription: No console.log.\n---\n\nBody.\n")
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--format", "json")
	var edges []graphEdge
	if err := json.Unmarshal([]byte(out), &edges); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	found := false
	for _, e := range edges {
		if e.Target == "codex" && e.Kind == "rule" && e.Path == "AGENTS.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected rule → codex → AGENTS.md edge, got:\n%s", out)
	}
}

func TestGraph_TextMatrixIncludesSpecsAndTargets(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	got := runGraph(t)
	if !strings.Contains(got, "spec") || !strings.Contains(got, "claude") || !strings.Contains(got, "cursor") {
		t.Errorf("expected matrix header, got:\n%s", got)
	}
	if !strings.Contains(got, "no-console-log") {
		t.Errorf("expected spec row no-console-log, got:\n%s", got)
	}
	if !strings.Contains(got, "code-reviewer") {
		t.Errorf("expected spec row code-reviewer, got:\n%s", got)
	}
	if !strings.Contains(got, "rule") {
		t.Errorf("expected rule kind cell, got:\n%s", got)
	}
	if !strings.Contains(got, "agent") {
		t.Errorf("expected agent kind cell, got:\n%s", got)
	}
}

func TestGraph_TextMatrixDeterministic(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	first := runGraph(t)
	second := runGraph(t)
	if first != second {
		t.Errorf("graph output not deterministic\nfirst:\n%s\nsecond:\n%s", first, second)
	}

	// Sorted specs: code-reviewer < no-console-log < other.
	idxA := strings.Index(first, "code-reviewer")
	idxB := strings.Index(first, "no-console-log")
	idxC := strings.Index(first, "other")
	if idxA < 0 || idxB < 0 || idxC < 0 {
		t.Fatalf("missing spec rows in:\n%s", first)
	}
	if idxA >= idxB || idxB >= idxC {
		t.Errorf("spec rows not sorted: code-reviewer=%d no-console-log=%d other=%d", idxA, idxB, idxC)
	}
}

func TestGraph_JSONFormatHasEdges(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--format", "json")
	var got []graphEdge
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(got) == 0 {
		t.Fatal("expected at least one edge in JSON output")
	}
	for _, e := range got {
		if e.Spec == "" || e.Kind == "" || e.Target == "" || e.Path == "" {
			t.Errorf("edge has empty field: %+v", e)
		}
	}
}

func TestGraph_MermaidFormatStartsWithGraph(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--format", "mermaid")
	if !strings.HasPrefix(out, "graph LR\n") {
		t.Errorf("mermaid must start with 'graph LR', got:\n%s", out)
	}
	if !strings.Contains(out, "-->") {
		t.Errorf("mermaid must contain edges, got:\n%s", out)
	}
}

func TestGraph_DOTFormatIsDigraph(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--format", "dot")
	if !strings.HasPrefix(out, "digraph agnostic_ai {") {
		t.Errorf("dot must start with 'digraph agnostic_ai {', got:\n%s", out)
	}
	if !strings.Contains(out, "->") {
		t.Errorf("dot must contain edges, got:\n%s", out)
	}
	if !strings.HasSuffix(strings.TrimSpace(out), "}") {
		t.Errorf("dot must end with '}', got:\n%s", out)
	}
}

func TestGraph_TargetFilterNarrowsToOneColumn(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--target", "claude", "--format", "json")
	var edges []graphEdge
	if err := json.Unmarshal([]byte(out), &edges); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(edges) == 0 {
		t.Fatal("expected at least one edge for claude")
	}
	for _, e := range edges {
		if e.Target != "claude" {
			t.Errorf("expected only claude edges, got %q", e.Target)
		}
	}
}

func TestGraph_SpecFilterNarrowsToOneRow(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--spec", "no-console-log", "--format", "json")
	var edges []graphEdge
	if err := json.Unmarshal([]byte(out), &edges); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(edges) == 0 {
		t.Fatal("expected edges for no-console-log")
	}
	for _, e := range edges {
		if e.Spec != "no-console-log" {
			t.Errorf("expected only no-console-log spec, got %q", e.Spec)
		}
	}
}

func TestGraph_KindFilterRule(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	out := runGraph(t, "--kind", "rule", "--format", "json")
	var edges []graphEdge
	if err := json.Unmarshal([]byte(out), &edges); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(edges) == 0 {
		t.Fatal("expected at least one rule edge")
	}
	for _, e := range edges {
		if e.Kind != "rule" {
			t.Errorf("expected only rule edges, got %q", e.Kind)
		}
	}
}

func TestGraph_EmptyBundleProducesEmptyMatrix(t *testing.T) {
	dir := setupEmptyGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	got := runGraph(t)
	if !strings.Contains(got, "(no spec → target edges to display)") {
		t.Errorf("expected empty-matrix sentinel, got:\n%s", got)
	}

	out := runGraph(t, "--format", "json")
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("expected '[]' for empty JSON, got: %q", out)
	}

	mer := runGraph(t, "--format", "mermaid")
	if strings.TrimSpace(mer) != "graph LR" {
		t.Errorf("expected lone 'graph LR' header, got: %q", mer)
	}
}

func TestGraph_UnknownFormatErrors(t *testing.T) {
	dir := setupGraphFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"graph", "--format", "yaml"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), `--format: expected "text", "mermaid", "dot", or "json", got "yaml"`) {
		t.Fatalf("expected unknown-format error, got %v", err)
	}
}

func TestGraph_SkipsAdaptersThatCannotRenderWhenNoTargetsAreSet(t *testing.T) {
	writeExplainTargetsProject(t, "[]")
	out, err := runCLI(t, "graph", "--format", "json")
	if err != nil {
		t.Fatalf("an adapter that cannot render must not fail graph without targets: %v\n%s", err, out)
	}
	if strings.Contains(out, `"target": "grok"`) || strings.Contains(out, `"target":"grok"`) {
		t.Errorf("grok cannot render this project, want no grok edge:\n%s", out)
	}
	if !strings.Contains(out, "claude") {
		t.Errorf("want claude edges, got:\n%s", out)
	}
}

// With no target configured the edges come from every adapter, and the
// text matrix dropped all of their columns.
func TestGraph_TextMatrixShowsTheTargetsOfAnEmptyTargetsList(t *testing.T) {
	writeExplainTargetsProject(t, "[]")
	out, err := runCLI(t, "graph", "--target", "claude")
	if err != nil {
		t.Fatalf("graph --target claude: %v\n%s", err, out)
	}
	header, _, _ := strings.Cut(out, "\n")
	if !strings.Contains(header, "claude") {
		t.Errorf("want a claude column, got:\n%s", out)
	}
}

func TestGraph_ConfiguredAdapterErrorStillFails(t *testing.T) {
	writeExplainTargetsProject(t, "[claude, grok]")
	if _, err := runCLI(t, "graph", "--format", "json"); err == nil {
		t.Fatal("expected configured grok emission to fail")
	}
}

// writeGraphProject writes agnostic-ai.yaml with the given targets and the
// given files under .agnostic-ai/, then moves into the project.
func writeGraphProject(t *testing.T, targets string, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	files["agnostic-ai.yaml"] = "version: 1\ntargets: " + targets + "\n"
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Chdir(t, dir)
	silence(t)
}

func TestGraph_SpecsSharingANameGetOneRowEach(t *testing.T) {
	writeGraphProject(t, "[claude, cursor, codex]", map[string]string{
		".agnostic-ai/rules/style.md":        "---\nname: style\ndescription: General style.\ntarget: claude\n---\n- Short.\n",
		".agnostic-ai/skills/style/SKILL.md": "---\nname: style\ndescription: Use to style\n---\nbody\n",
	})

	got := runGraph(t)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and two rows, got:\n%s", got)
	}
	if f := strings.Fields(lines[1]); len(f) != 6 || f[0] != "style" || f[1] != "(rule)" || f[3] != "rule" || f[4] != "-" || f[5] != "-" {
		t.Errorf("want the rule row first, reaching claude only, got %q", lines[1])
	}
	if f := strings.Fields(lines[2]); len(f) != 6 || f[0] != "style" || f[1] != "(skill)" || f[3] != "skill" {
		t.Errorf("want the skill row second, got %q", lines[2])
	}

	// A name used once keeps its plain label.
	if one := runGraph(t, "--kind", "rule"); !strings.Contains(one, "\nstyle |") {
		t.Errorf("want a plain label for a lone row, got:\n%s", one)
	}
}

func TestGraph_TextMatrixHasNoTrailingSpaces(t *testing.T) {
	writeGraphProject(t, "[claude, cursor, codex]", map[string]string{
		".agnostic-ai/mcps/fs.yaml": "name: fs\ncommand: /usr/bin/false\n",
	})

	got := runGraph(t)
	if !strings.Contains(got, "fs ") {
		t.Fatalf("want an fs row, got:\n%s", got)
	}
	for line := range strings.SplitSeq(got, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("line ends with a space: %q", line)
		}
	}
}

// graphEdgeLines returns the lines of out that hold arrow, trimmed.
func graphEdgeLines(out, arrow string) []string {
	var lines []string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, arrow) {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func TestGraph_DOTLinksEachSpecToItsOwnFiles(t *testing.T) {
	writeGraphProject(t, "[claude, cursor]", map[string]string{
		".agnostic-ai/rules/a.md":             "---\nname: a\ndescription: x\n---\n- x\n",
		".agnostic-ai/skills/claude/SKILL.md": "---\nname: claude\ndescription: Use to x\n---\nbody\n",
	})

	out := runGraph(t, "--format", "dot")
	edges := graphEdgeLines(out, " -> ")
	if len(edges) != 4 {
		t.Fatalf("want one edge per file, got %d:\n%s", len(edges), out)
	}
	seen := map[string]bool{}
	for _, line := range edges {
		if seen[line] {
			t.Errorf("repeated edge line: %s", line)
		}
		seen[line] = true
		parts := strings.Split(strings.TrimSuffix(line, ";"), " -> ")
		if len(parts) != 2 {
			t.Errorf("want one arrow per line, got: %s", line)
			continue
		}
		if parts[0] == parts[1] {
			t.Errorf("self loop: %s", line)
		}
	}
	for _, want := range []string{
		`"spec:rule:a" -> "file:claude:.claude/rules/a.md";`,
		`"spec:skill:claude" -> "file:claude:.claude/skills/claude/SKILL.md";`,
		`"spec:skill:claude" [label="claude"];`,
		`subgraph "cluster_cursor" {`,
		`"file:cursor:.cursor/rules/a.mdc" [label=".cursor/rules/a.mdc"];`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s in:\n%s", want, out)
		}
	}
}

func TestGraph_MermaidKeepsSimilarNamesApart(t *testing.T) {
	writeGraphProject(t, "[claude, cursor]", map[string]string{
		".agnostic-ai/rules/a-b.md": "---\nname: a-b\ndescription: x\n---\n- x\n",
		".agnostic-ai/rules/a_b.md": "---\nname: a_b\ndescription: x\n---\n- x\n",
	})

	out := runGraph(t, "--format", "mermaid")
	edges := graphEdgeLines(out, "-->")
	if len(edges) != 4 {
		t.Fatalf("want one edge per file, got %d:\n%s", len(edges), out)
	}
	sources, seen := map[string]bool{}, map[string]bool{}
	for _, line := range edges {
		if seen[line] {
			t.Errorf("repeated edge line: %s", line)
		}
		seen[line] = true
		f := strings.Fields(line)
		if len(f) != 3 || f[1] != "-->" || f[0] == f[2] {
			t.Errorf("want `spec --> file`, got: %s", line)
			continue
		}
		sources[f[0]] = true
	}
	if len(sources) != 2 {
		t.Errorf("a-b and a_b must be two nodes, got %d:\n%s", len(sources), out)
	}
	for _, want := range []string{`["a-b"]`, `["a_b"]`, `["claude"]`, "  end\n", `[".claude/rules/a-b.md"]`} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s in:\n%s", want, out)
		}
	}
}

func lonelyGraphProject(t *testing.T) {
	t.Helper()
	writeGraphProject(t, "[claude, cursor]", map[string]string{
		".agnostic-ai/rules/lonely.md": "---\nname: lonely\ndescription: x\ntarget: windsurf\n---\n- x\n",
		".agnostic-ai/rules/shared.md": "---\nname: shared\ndescription: x\n---\n- x\n",
	})
}

func TestGraph_UnknownSpecErrors(t *testing.T) {
	lonelyGraphProject(t)

	for _, format := range []string{"text", "json", "dot"} {
		_, err := runCLI(t, "graph", "--spec", "nope", "--format", format)
		if err == nil || !strings.Contains(err.Error(), `unknown --spec "nope"`) {
			t.Errorf("--format %s: want an error naming --spec, got %v", format, err)
		}
	}
	_, err := runCLI(t, "graph", "--spec", "lonelx")
	if err == nil || !strings.Contains(err.Error(), "did you mean lonely?") {
		t.Errorf("want a suggestion for a near miss, got %v", err)
	}
}

func TestGraph_SpecNoTargetEmitsStillGetsARow(t *testing.T) {
	lonelyGraphProject(t)

	if got, want := runGraph(t, "--spec", "lonely"), "spec   | claude cursor\nlonely | -      -\n"; got != want {
		t.Errorf("--spec lonely:\n got %q\nwant %q", got, want)
	}
	if got, want := runGraph(t, "--spec", "lonely", "--target", "cursor"), "spec   | cursor\nlonely | -\n"; got != want {
		t.Errorf("--spec lonely --target cursor:\n got %q\nwant %q", got, want)
	}
	if got, want := runGraph(t), "spec   | claude cursor\nlonely | -      -\nshared | rule   rule\n"; got != want {
		t.Errorf("full graph:\n got %q\nwant %q", got, want)
	}
	// A known spec that the kind filter drops is not a typo and has no row.
	if got := runGraph(t, "--spec", "lonely", "--kind", "skill"); !strings.Contains(got, "(no spec → target edges to display)") {
		t.Errorf("want the empty note, got:\n%s", got)
	}
	if got := runGraph(t, "--spec", "lonely", "--json"); strings.TrimSpace(got) != "[]" {
		t.Errorf("want no JSON edges for lonely, got:\n%s", got)
	}
}
