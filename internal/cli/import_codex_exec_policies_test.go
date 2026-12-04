package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/config"
)

func TestImportFromCodex_ExecPolicies_CapturedToOverlay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".codex/rules/default.rules"), `# Always allow build/test commands.
prefix_rule(
    pattern = ["composer", "test"],
    decision = "allow",
)
# match: composer test
# match: composer test -- --filter Foo

prefix_rule(
    pattern = ["rm", "-rf", "/"],
    decision = "forbidden",
)
`)
	if err := importFromCodex(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies.yaml")
	data, err := os.ReadFile(overlay)
	if err != nil {
		t.Fatalf("expected overlay written: %v", err)
	}
	var policies []config.CodexExecPolicy
	if err := yaml.Unmarshal(data, &policies); err != nil {
		t.Fatalf("invalid yaml: %v\n%s", err, data)
	}
	if len(policies) != 2 {
		t.Fatalf("expected 2 policies, got %d:\n%s", len(policies), data)
	}

	// First policy: composer test, allow, justification + matches.
	p := policies[0]
	if !slices.Equal(p.Pattern, []string{"composer", "test"}) {
		t.Errorf("policy[0] pattern = %v, want [composer test]", p.Pattern)
	}
	if p.Decision != "allow" {
		t.Errorf("policy[0] decision = %q, want allow", p.Decision)
	}
	if !strings.Contains(p.Justification, "Always allow build/test commands.") {
		t.Errorf("policy[0] justification missing comment: %q", p.Justification)
	}
	if !slices.Equal(p.Match, []string{"composer test", "composer test -- --filter Foo"}) {
		t.Errorf("policy[0] match = %v", p.Match)
	}

	// Second policy: rm -rf /, forbidden.
	p = policies[1]
	if !slices.Equal(p.Pattern, []string{"rm", "-rf", "/"}) {
		t.Errorf("policy[1] pattern = %v", p.Pattern)
	}
	if p.Decision != "forbidden" {
		t.Errorf("policy[1] decision = %q", p.Decision)
	}
}

func TestSync_ImportAfterTranslatedPoliciesKeepsTranslatingPermissions(t *testing.T) {
	config := "targets: [codex]\noutputs:\n  codex:\n    exec-policies-from-permissions: true\n  claude:\n    settings:\n      permissions:\n        allow: [%s]\n"
	dir := budgetProject(t, fmt.Sprintf(config, `"Bash(git diff:*)"`))
	captureLogOut(t)
	for _, args := range [][]string{{"sync"}, {"import", "codex"}} {
		if out, err := runCLI(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies.yaml")); !os.IsNotExist(err) {
		t.Errorf("import captured generated policies as an overlay: %v", err)
	}
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\n"+fmt.Sprintf(config, `"Bash(git diff:*)", "Bash(go test:*)"`))
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync after import: %v\n%s", err, out)
	}
	got := readFile(t, filepath.Join(dir, ".codex/rules/default.rules"))
	if !strings.Contains(got, `pattern = ["go", "test"]`) || strings.Contains(got, "justification") {
		t.Errorf("sync after import stopped translating permissions:\n%s", got)
	}
}

// Missing default.rules is silent — most projects do not have one.
func TestImportFromCodex_ExecPolicies_NoFile_NoOverlay(t *testing.T) {
	dir := t.TempDir()
	if err := importFromCodex(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies.yaml")
	if _, err := os.Stat(overlay); !os.IsNotExist(err) {
		t.Errorf("expected no overlay when default.rules absent, got: %v", err)
	}
}

// Empty default.rules captures nothing (no surprise overlay).
func TestImportFromCodex_ExecPolicies_EmptyFile_NoOverlay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".codex/rules/default.rules"), "# only comments\n")
	if err := importFromCodex(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies.yaml")
	if _, err := os.Stat(overlay); !os.IsNotExist(err) {
		t.Errorf("expected no overlay when default.rules has no rules, got: %v", err)
	}
}

// Regression for #277: when justification + match are expressed as
// kwargs inside the prefix_rule(...) call (the form codex CLI itself
// emits when authors hand-write the file), they must round-trip into
// the captured overlay alongside pattern + decision.
func TestParseCodexExecPolicies_InlineKwargs(t *testing.T) {
	body := `prefix_rule(
    pattern = ["rm", "-rf", "/"],
    decision = "forbidden",
    justification = "Never remove the filesystem root.",
    match = ["rm -rf /"],
)
`
	got, err := parseCodexExecPolicies(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1, got %d", len(got))
	}
	p := got[0]
	if !slices.Equal(p.Pattern, []string{"rm", "-rf", "/"}) {
		t.Errorf("pattern = %v", p.Pattern)
	}
	if p.Decision != "forbidden" {
		t.Errorf("decision = %q", p.Decision)
	}
	if p.Justification != "Never remove the filesystem root." {
		t.Errorf("justification = %q", p.Justification)
	}
	if !slices.Equal(p.Match, []string{"rm -rf /"}) {
		t.Errorf("match = %v", p.Match)
	}
}

// Regression for #283: a comment block on the first lines of the file
// separated from the first prefix_rule by a blank line is the file
// header, not the first rule's justification. The importer writes it to
// a sidecar .txt overlay so the emitter can re-render it above the
// rules on the next sync.
func TestImportFromCodex_ExecPolicies_FileHeaderCommentCaptured(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".codex/rules/default.rules"), `# Codex exec-policy rules for Phel.
# Keep the list short — every rule slows the agent.

prefix_rule(
    pattern = ["rm", "-rf", "/"],
    decision = "forbidden",
)
`)
	if err := importFromCodex(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	// Header sidecar carries the file-level comment, un-prefixed.
	header, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies-header.txt"))
	if err != nil {
		t.Fatalf("expected header sidecar written: %v", err)
	}
	want := "Codex exec-policy rules for Phel.\nKeep the list short — every rule slows the agent.\n"
	if string(header) != want {
		t.Errorf("header sidecar mismatch:\ngot:  %q\nwant: %q", header, want)
	}
	// Main overlay still carries the single rule, with NO justification
	// (the leading comment belongs to the file, not the rule).
	data, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies.yaml"))
	if err != nil {
		t.Fatalf("expected rules overlay written: %v", err)
	}
	var policies []config.CodexExecPolicy
	if err := yaml.Unmarshal(data, &policies); err != nil {
		t.Fatalf("invalid yaml: %v\n%s", err, data)
	}
	if len(policies) != 1 {
		t.Fatalf("expected 1 policy, got %d", len(policies))
	}
	if policies[0].Justification != "" {
		t.Errorf("justification leaked file-level comment: %q", policies[0].Justification)
	}
}

// When the leading `#` block is glued to the first prefix_rule with no
// blank-line separator, it is still that rule's justification — only the
// blank line between header + rule promotes the block to file-level.
func TestImportFromCodex_ExecPolicies_NoBlankLine_StaysAsJustification(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".codex/rules/default.rules"), `# Allow build commands.
prefix_rule(
    pattern = ["composer", "test"],
    decision = "allow",
)
`)
	if err := importFromCodex(dir, rootSources()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies-header.txt")); !os.IsNotExist(err) {
		t.Errorf("header sidecar must not exist when comment is glued to first rule, got: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai/overlays/codex.exec-policies.yaml"))
	if err != nil {
		t.Fatalf("read overlay: %v", err)
	}
	var policies []config.CodexExecPolicy
	if err := yaml.Unmarshal(data, &policies); err != nil {
		t.Fatalf("invalid yaml: %v", err)
	}
	if len(policies) != 1 || !strings.Contains(policies[0].Justification, "Allow build commands.") {
		t.Errorf("expected first rule to carry the comment as justification, got %+v", policies)
	}
}

// parseCodexExecPolicies handles single-line prefix_rule too. Uses
// "prompt" (the real Codex CLI literal) rather than the retired "ask"
// spelling; parsing itself is enum-agnostic, but the example should not
// read as confirmation that "ask" is still valid.
func TestParseCodexExecPolicies_SingleLineCall(t *testing.T) {
	body := `prefix_rule(pattern = ["sudo"], decision = "prompt")` + "\n"
	got, err := parseCodexExecPolicies(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1, got %d", len(got))
	}
	if !slices.Equal(got[0].Pattern, []string{"sudo"}) {
		t.Errorf("pattern = %v", got[0].Pattern)
	}
	if got[0].Decision != "prompt" {
		t.Errorf("decision = %q", got[0].Decision)
	}
}
