package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestNewRule_ScaffoldsDirectoryScope(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	silence(t)
	cmd := NewRootCmd("test")
	cmd.SetArgs([]string{"new", "rule", "payments", "--dir", "services/payments"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(".agnostic-ai/rules/payments.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "scope: services/payments") || strings.Contains(string(body), "alwaysApply:") || strings.Contains(string(body), "globs:") {
		t.Errorf("unexpected scaffold: %s", body)
	}
}

func TestSync_ScopedContextDoesNotEnterRootInstructions(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	if err := os.WriteFile("agnostic-ai.yaml", []byte("version: 1\ntargets: [claude, codex, gemini, cursor, copilot]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".agnostic-ai/rules", 0o755); err != nil {
		t.Fatal(err)
	}
	for name, scope := range map[string]string{"payments": "services/payments", "refunds": "services/payments/refunds", "catalog": "services/catalog"} {
		body := "---\nname: " + name + "\nscope: " + scope + "\n---\n\nOnly " + name + " convention.\n"
		if err := os.WriteFile(filepath.Join(".agnostic-ai/rules", name+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := NewRootCmd("test")
	cmd.SetArgs([]string{"sync", "--all"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"AGENTS.md", "GEMINI.md", "CLAUDE.md"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "Only payments convention.") {
			t.Errorf("scoped rule leaked to %s", path)
		}
	}
	for _, path := range []string{"services/payments/AGENTS.md", "services/payments/GEMINI.md"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "Only payments convention.") || strings.Contains(string(b), "Only refunds convention.") || strings.Contains(string(b), "Only catalog convention.") {
			t.Errorf("wrong scope in %s: %s", path, b)
		}
	}
	cmd = NewRootCmd("test")
	cmd.SetArgs([]string{"sync", "--check"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestSync_FirstSummaryOnlyListsScopedRulesWrittenForEachTarget(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [jules, codex]\nbuiltins: []\non-unsupported: warn\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/rules/root.md"), "---\nname: visible-root\n---\nKeep the root marker.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/rules/directory.md"), "---\nname: directory-only\nscope: src\n---\nKeep the directory marker.\n")
	log := captureLog(t)
	out, err := runCLI(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	output := log.String() + out
	if !strings.Contains(output, `jules: scoped rule "directory-only" skipped`) {
		t.Errorf("sync must explain the skipped rule:\n%s", output)
	}
	_, jules, foundJules := strings.Cut(output, "jules now reads, from .agnostic-ai/:")
	jules, codex, foundCodex := strings.Cut(jules, "codex now reads, from .agnostic-ai/:")
	if !foundJules || !foundCodex {
		t.Fatalf("expected both target summaries:\n%s", output)
	}
	if !strings.Contains(jules, "visible-root") || strings.Contains(jules, "directory-only") {
		t.Errorf("Jules reads only the root rule:\n%s", jules)
	}
	if !strings.Contains(codex, "directory-only") {
		t.Errorf("Codex reads the directory rule:\n%s", codex)
	}
	root, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(root), "Keep the root marker.") || strings.Contains(string(root), "Keep the directory marker.") {
		t.Errorf("root instructions = %q, err = %v", root, err)
	}
	scoped, err := os.ReadFile(filepath.Join(dir, "src/AGENTS.md"))
	if err != nil || !strings.Contains(string(scoped), "Keep the directory marker.") {
		t.Errorf("scoped instructions = %q, err = %v", scoped, err)
	}
}

func TestSync_ScopedContextLifecycle(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	if err := os.WriteFile("agnostic-ai.yaml", []byte("version: 1\ntargets: [codex, amp]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".agnostic-ai/rules", 0755); err != nil {
		t.Fatal(err)
	}
	source := ".agnostic-ai/rules/payments.md"
	write := func(scope, body string) {
		t.Helper()
		if err := os.WriteFile(source, []byte("---\nname: payments\nscope: "+scope+"\n---\n"+body+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		t.Helper()
		cmd := NewRootCmd("test")
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	}
	write("payments", "first version")
	run("sync")
	write("payments", "second version")
	run("sync", "--backup")
	run("revert", "--force")
	content, err := os.ReadFile("payments/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "first version") {
		t.Fatalf("shared backup was not restored once: %s", content)
	}
	run("sync")
	write("billing", "moved convention")
	run("sync")
	if _, err := os.Stat("payments/AGENTS.md"); !os.IsNotExist(err) {
		t.Fatalf("old scope still present: %v", err)
	}
	content, err = os.ReadFile("billing/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "moved convention") {
		t.Fatal("new scope missing")
	}
	run("sync", "--only", "codex")
	run("sync", "--check")
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	run("sync")
	if _, err := os.Stat("billing/AGENTS.md"); !os.IsNotExist(err) {
		t.Fatalf("deleted rule remains: %v", err)
	}
}

func TestScopedContext_InspectionMatchesSync(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	if err := os.WriteFile("agnostic-ai.yaml", []byte("version: 1\ntargets: [codex, cursor]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".agnostic-ai/rules", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".agnostic-ai/rules/payments.md", []byte("---\nname: payments\nscope: payments\n---\nPayment conventions.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	edges, err := computeGraphEdges(b, cfg, graphFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("want one edge per reader, got %+v", edges)
	}
	for _, e := range edges {
		if e.Path != "payments/AGENTS.md" {
			t.Errorf("unexpected graph path: %+v", e)
		}
	}
	report, err := traceFile("payments/AGENTS.md", cfg, b, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Sources) != 1 || report.Sources[0].Name != "payments" {
		t.Fatalf("wrong scoped sources: %+v", report)
	}
	root, err := traceFile("AGENTS.md", cfg, b, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range root.Sources {
		if src.Name == "payments" {
			t.Fatalf("scoped source leaked into root trace: %+v", root)
		}
	}
}

// new --scope <dir> named a rule's directory before --scope meant where
// specs live. A value that is not a scope still names the directory.
func TestNewRule_ScopeWithADirectoryStillScaffoldsItAndWarns(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	_, stderr, err := runSplit(t, "new", "rule", "payments", "--scope", "services/payments")
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(".agnostic-ai/rules/payments.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "scope: services/payments") {
		t.Errorf("unexpected scaffold: %s", body)
	}
	if strings.Count(stderr, "deprecated") != 1 || !strings.Contains(stderr, "--dir services/payments") {
		t.Errorf("stderr=%q, want one notice naming --dir services/payments", stderr)
	}
}

func TestNewRule_DirPrintsNoNotice(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	_, stderr, err := runSplit(t, "new", "rule", "payments", "--dir", "services/payments")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr, "deprecated") {
		t.Errorf("--dir warned: %q", stderr)
	}
}

func TestNew_ScopeValuesAreNotDirectories(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	silence(t)
	if _, _, err := runSplit(t, "new", "rule", "a", "--scope", "project"); err != nil {
		t.Fatalf("--scope project: %v", err)
	}
	body, err := os.ReadFile(".agnostic-ai/rules/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "scope:") {
		t.Errorf("--scope project wrote a directory scope: %s", body)
	}
}

func TestNew_DirRules(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"new", "agent", "a", "--dir", "services"}, "--dir is supported only for rules"},
		{[]string{"new", "rule", "a", "--dir", ""}, "--dir needs a value"},
		{[]string{"new", "rule", "a", "--dir", "x", "--scope", "y/z"}, "--scope y/z"},
	} {
		if _, _, err := runSplit(t, tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: err=%v, want %q", tc.args, err, tc.want)
		}
	}
}

// A value that does not read as a directory is a mistyped scope, most
// likely "global", the old word for user. It must not create a rule.
func TestNew_MistypedScopeIsNotTakenForADirectory(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	// A directory named like a scope does not make the slip a path.
	for _, name := range []string{"global", "user"} {
		if err := os.Mkdir(name, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := runSplit(t, "new", "skill", "a", "--scope", "services/payments"); err == nil || strings.Contains(err.Error(), "--dir") {
		t.Errorf("a skill has no directory, so the error must not offer --dir: %v", err)
	}
	for _, args := range [][]string{
		{"new", "rule", "a", "--scope", "global"},
		{"new", "rule", "a", "--scope", "Local"},
		{"new", "rule", "a", "--scope", ""},
		{"new", "rule", "a", "--scope", "Global"},
		{"new", "rule", "a", "--scope", "USER"},
	} {
		_, stderr, err := runSplit(t, args...)
		if err == nil || !strings.Contains(err.Error(), "--scope must be project, local, or user") || !strings.Contains(err.Error(), "--dir") {
			t.Errorf("%v: err=%v, want the three scopes and --dir named", args, err)
		}
		if strings.Contains(stderr, "deprecated") {
			t.Errorf("%v: warned about a spelling the user did not mean: %q", args, stderr)
		}
	}
	if entries, _ := os.ReadDir(".agnostic-ai/rules"); len(entries) != 0 {
		t.Errorf("a mistyped scope created a rule: %v", entries)
	}
}

// A top-level directory has no separator, so it counts as the older
// spelling only when it exists.
func TestNewRule_ScopeWithAnExistingTopLevelDirectoryStillWorks(t *testing.T) {
	dir := setupEmptyProject(t)
	testutil.Chdir(t, dir)
	if err := os.Mkdir("services", 0o755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := runSplit(t, "new", "rule", "a", "--scope", "services"); err != nil || !strings.Contains(stderr, "--dir services") {
		t.Errorf("err=%v stderr=%q, want the rule created with a notice", err, stderr)
	}
}
