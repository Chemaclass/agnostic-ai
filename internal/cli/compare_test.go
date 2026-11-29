package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func setupCompareFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"agnostic-ai.yaml": "targets: [claude, cursor]\n",
		"backend/main.go":  "package main\n",
		".agnostic-ai/agents/reviewer.md": `---
name: reviewer
description: Reviews diffs.
tools: [Read, Grep]
model: claude-sonnet-4-6
---

Review the diff.
`,
		".agnostic-ai/agents/claude-only.md": `---
name: claude-only
description: Claude helper.
target-exclude: cursor
model: opus
---

Help.
`,
		".agnostic-ai/rules/go-style.md": `---
name: go-style
description: Go conventions.
globs: "**/*.go"
alwaysApply: false
---

Use gofmt.
`,
		".agnostic-ai/rules/backend/api.md": `---
name: api
description: API rules.
globs: "backend/**/*.go"
---

Wrap errors.
`,
		".agnostic-ai/rules/always.md": `---
name: always
description: Always on.
---

Be kind.
`,
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runCompare(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(append([]string{"compare"}, args...))
	err := root.Execute()
	return out.String(), err
}

func compareJSON(t *testing.T, args ...string) compareOutput {
	t.Helper()
	raw, err := runCompare(t, append(args, "--json")...)
	if err != nil {
		t.Fatal(err)
	}
	var got compareOutput
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("decode: %v\n%s", err, raw)
	}
	return got
}

func findCompareResult(t *testing.T, out compareOutput, path, field, target string) compareResult {
	t.Helper()
	for _, s := range out.Specs {
		if s.Path != path {
			continue
		}
		for _, f := range s.Fields {
			if f.Field != field {
				continue
			}
			for _, r := range f.Results {
				if r.Target == target {
					return r
				}
			}
		}
	}
	t.Fatalf("no result for %s %s %s in %+v", path, field, target, out.Specs)
	return compareResult{}
}

func TestCompare_ReportsPreservedFieldOnBothTargets(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	out := compareJSON(t, "claude", "cursor")

	for target, path := range map[string]string{
		"claude": ".claude/agents/reviewer.md",
		"cursor": ".cursor/agents/reviewer.md",
	} {
		r := findCompareResult(t, out, ".agnostic-ai/agents/reviewer.md", "model", target)
		if r.Status != statusPreserved {
			t.Errorf("%s model: status %q, want preserved", target, r.Status)
		}
		if len(r.Paths) != 1 || r.Paths[0] != path {
			t.Errorf("%s model: paths %v, want [%s]", target, r.Paths, path)
		}
	}
}

func TestCompare_ReportsKnownLossWithAdapterReason(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	out := compareJSON(t, "claude", "cursor")

	if r := findCompareResult(t, out, ".agnostic-ai/agents/reviewer.md", "tools", "claude"); r.Status != statusPreserved {
		t.Errorf("claude tools: status %q, want preserved", r.Status)
	}
	r := findCompareResult(t, out, ".agnostic-ai/agents/reviewer.md", "tools", "cursor")
	if r.Status != statusUnsupported {
		t.Errorf("cursor tools: status %q, want unsupported", r.Status)
	}
	if !strings.Contains(r.Reason, "readonly: true") {
		t.Errorf("cursor tools: reason %q must carry the adapter's next step", r.Reason)
	}
}

func TestCompare_ReportsTranslatedRuleActivation(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	out := compareJSON(t, "claude", "cursor")

	r := findCompareResult(t, out, ".agnostic-ai/rules/go-style.md", "globs", "claude")
	if r.Status != statusTranslated {
		t.Errorf("claude globs: status %q, want translated (written as paths)", r.Status)
	}
	if len(r.Paths) != 1 || r.Paths[0] != ".claude/rules/go-style.md" {
		t.Errorf("claude globs: paths %v", r.Paths)
	}
	if r := findCompareResult(t, out, ".agnostic-ai/rules/go-style.md", "globs", "cursor"); r.Status != statusPreserved {
		t.Errorf("cursor globs: status %q, want preserved", r.Status)
	}
}

func TestCompare_ReportsRenamedValuesUnderTheSameKeyAsTranslated(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	out := compareJSON(t, "claude", "gemini")

	// Gemini keeps the `tools` key but rewrites Read and Grep to its own
	// tool names, so the key alone must not read as preserved.
	r := findCompareResult(t, out, ".agnostic-ai/agents/reviewer.md", "tools", "gemini")
	if r.Status != statusTranslated {
		t.Errorf("gemini tools: status %q, want translated", r.Status)
	}
	if len(r.Paths) != 1 || r.Paths[0] != ".gemini/agents/reviewer.md" {
		t.Errorf("gemini tools: paths %v", r.Paths)
	}
}

func TestCompare_ReportsTargetExclusionWithNextStep(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	out := compareJSON(t, "claude", "cursor")

	r := findCompareResult(t, out, ".agnostic-ai/agents/claude-only.md", "model", "cursor")
	if r.Status != statusExcluded {
		t.Errorf("cursor model: status %q, want excluded", r.Status)
	}
	if !strings.Contains(r.Next, ".agnostic-ai/agents/claude-only.md") {
		t.Errorf("exclusion next step must point at the source: %q", r.Next)
	}
	if r := findCompareResult(t, out, ".agnostic-ai/agents/claude-only.md", "model", "claude"); r.Status != statusPreserved {
		t.Errorf("claude model: status %q, want preserved", r.Status)
	}
}

func TestCompare_ReportsScopedUnionTranslation(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	out := compareJSON(t, "claude", "codex")

	if r := findCompareResult(t, out, ".agnostic-ai/rules/backend/api.md", "scope", "claude"); r.Status != statusTranslated {
		t.Errorf("claude scope: status %q, want translated", r.Status)
	}
	r := findCompareResult(t, out, ".agnostic-ai/rules/backend/api.md", "scope", "codex")
	if r.Status != statusTranslated {
		t.Errorf("codex scope: status %q, want translated", r.Status)
	}
	if len(r.Paths) != 1 || r.Paths[0] != "backend/AGENTS.md" {
		t.Errorf("codex scope: paths %v, want backend/AGENTS.md", r.Paths)
	}
	// An unscoped rule's globs reach codex as an "Applies to:" line in the
	// inlined AGENTS.md section, not as a filter.
	r = findCompareResult(t, out, ".agnostic-ai/rules/go-style.md", "globs", "codex")
	if r.Status != statusTranslated {
		t.Errorf("codex globs: status %q, want translated", r.Status)
	}
	if len(r.Paths) != 1 || r.Paths[0] != "AGENTS.md" {
		t.Errorf("codex globs: paths %v, want AGENTS.md", r.Paths)
	}
}

func TestCompare_OrdersSpecsAndFieldsStablyAndStatesCoverage(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	first, err := runCompare(t, "claude", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	second, err := runCompare(t, "claude", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("output is not deterministic:\n%s\n---\n%s", first, second)
	}
	for _, want := range []string{
		"coverage: agent and skill fields, rule scope/activation, hook configuration, MCP connection fields, and portable permissions",
		"agent claude-only  .agnostic-ai/agents/claude-only.md",
		"tools (differs)",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %q in:\n%s", want, first)
		}
	}
	order := []string{
		".agnostic-ai/agents/claude-only.md",
		".agnostic-ai/agents/reviewer.md",
		".agnostic-ai/rules/backend/api.md",
		".agnostic-ai/rules/go-style.md",
	}
	last := -1
	for _, p := range order {
		i := strings.Index(first, p)
		if i <= last {
			t.Errorf("%s out of order in:\n%s", p, first)
		}
		last = i
	}
	if strings.Contains(first, "rules/always.md") {
		t.Errorf("a rule without scope or activation fields must not be listed:\n%s", first)
	}
	at := strings.Index(first, "agents/reviewer.md")
	if at < 0 {
		t.Fatalf("agents/reviewer.md not listed in:\n%s", first)
	}
	reviewer := first[at:]
	if strings.Index(reviewer, "  tools") > strings.Index(reviewer, "  model") {
		t.Errorf("fields must follow source order:\n%s", reviewer)
	}
}

func TestCompare_WritesNothing(t *testing.T) {
	dir := setupCompareFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	before := snapshotTree(t, dir)
	if _, err := runCompare(t, "claude", "cursor"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCompare(t, "codex", "gemini", "--json"); err != nil {
		t.Fatal(err)
	}
	if after := snapshotTree(t, dir); !reflect.DeepEqual(after, before) {
		t.Errorf("compare changed the filesystem:\nbefore: %v\nafter: %v", before, after)
	}
}

func TestCompare_RejectsInvalidTargets(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	cases := map[string][]string{
		"unknown target": {"claude", "nope"},
		"same target":    {"cursor", "cursor"},
		"one target":     {"claude"},
	}
	for name, args := range cases {
		if _, err := runCompare(t, args...); err == nil {
			t.Errorf("%s: expected an error for %v", name, args)
		}
	}
}

func TestCompare_IgnoresReaderConflictsWithTargetsOutsideThePair(t *testing.T) {
	dir := setupCompareFixture(t)
	// codex writes backend/AGENTS.md; kiro would load it globally if both
	// synced together. compare writes nothing, so that is no reason to fail.
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("targets: [claude, codex]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)
	if _, err := runCompare(t, "claude", "kiro"); err != nil {
		t.Errorf("compare claude kiro: %v", err)
	}
}

func TestCompare_FailsOnInvalidSpec(t *testing.T) {
	dir := setupCompareFixture(t)
	bad := "---\nname: bad\nscope: ../outside\n---\n\nBody.\n"
	if err := os.WriteFile(filepath.Join(dir, ".agnostic-ai", "rules", "bad.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)
	if _, err := runCompare(t, "claude", "cursor"); err == nil {
		t.Error("expected an error for a rule scope outside the project")
	}
}

func TestCompare_FailsOnInvalidProjectConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("targets: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, dir)
	silence(t)
	if _, err := runCompare(t, "claude", "cursor"); err == nil {
		t.Error("expected an error for an invalid agnostic-ai.yaml")
	}
}

func TestCompare_ReportsSkillFieldsAndCodexPolicyTranslation(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Review code.\nargument-hint: '[file]'\neffort: high\nlicense: MIT\ndisable-model-invocation: true\n---\n\nReview.\n")
	out := compareJSON(t, "claude", "codex")
	path := ".agnostic-ai/skills/review/SKILL.md"
	for _, field := range []string{"description", "argument-hint", "effort", "license", "disable-model-invocation"} {
		if r := findCompareResult(t, out, path, field, "claude"); r.Status != statusPreserved {
			t.Errorf("claude %s: %q, want preserved", field, r.Status)
		}
	}
	for _, field := range []string{"argument-hint", "effort"} {
		r := findCompareResult(t, out, path, field, "codex")
		if r.Status != statusUnsupported || !strings.Contains(r.Reason, "the skill file has no "+field+" field") {
			t.Errorf("codex %s: %+v, want unsupported with coverage reason", field, r)
		}
	}
	if r := findCompareResult(t, out, path, "license", "codex"); r.Status != statusPreserved {
		t.Errorf("codex license: %+v, want preserved", r)
	}
	r := findCompareResult(t, out, path, "disable-model-invocation", "codex")
	if r.Status != statusTranslated || len(r.Paths) != 1 || r.Paths[0] != ".agents/skills/review/agents/openai.yaml" {
		t.Errorf("codex manual policy: %+v, want translated into openai.yaml", r)
	}
	if !strings.Contains(out.Coverage, "skill fields") || strings.Contains(out.Coverage, "skills, hooks") {
		t.Errorf("coverage must include skills: %s", out.Coverage)
	}
}

func TestCompare_ReportsExcludedSkillAndUnsupportedKind(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	writeFile(t, ".agnostic-ai/skills/claude-only/SKILL.md", "---\nname: claude-only\ndescription: Review.\ntarget: claude\nargument-hint: '[file]'\n---\n\nReview.\n")
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Review.\nargument-hint: '[file]'\n---\n\nReview.\n")
	out := compareJSON(t, "claude", "jules")
	if r := findCompareResult(t, out, ".agnostic-ai/skills/claude-only/SKILL.md", "argument-hint", "jules"); r.Status != statusExcluded {
		t.Errorf("filtered skill: %+v, want excluded", r)
	}
	if r := findCompareResult(t, out, ".agnostic-ai/skills/review/SKILL.md", "argument-hint", "jules"); r.Status != statusUnsupported {
		t.Errorf("unsupported skill: %+v, want unsupported", r)
	}
}

func TestCompare_ReportsSkillFieldsPreservedInOptedInOpenCodeCommands(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Review code.\nmodel: provider/review-model\nagent: reviewer\nsubtask: true\nargument-hint: '[file]'\n---\n\nReview.\n")
	const path = ".agnostic-ai/skills/review/SKILL.md"
	for _, mirror := range []bool{true, false} {
		value := "false"
		if mirror {
			value = "true"
		}
		writeFile(t, "agnostic-ai.yaml", "targets: [claude, opencode]\noutputs:\n  opencode:\n    emit-skills-as-commands: "+value+"\n")
		out := compareJSON(t, "claude", "opencode")
		for _, field := range []string{"model", "agent", "subtask"} {
			r := findCompareResult(t, out, path, field, "opencode")
			want := statusUnsupported
			if mirror {
				want = statusPreserved
			}
			if r.Status != want {
				t.Errorf("%s with mirror %v: %+v, want %s", field, mirror, r, want)
			}
			if mirror && (len(r.Paths) != 1 || r.Paths[0] != ".opencode/commands/skill-review.md") {
				t.Errorf("%s: paths %v, want command mirror", field, r.Paths)
			}
		}
		if r := findCompareResult(t, out, path, "argument-hint", "opencode"); r.Status != statusUnsupported {
			t.Errorf("argument-hint: %+v, want unsupported", r)
		}
	}
}

func TestCompare_ReportsSkillFieldsPreservedInOptedInGeminiCommands(t *testing.T) {
	testutil.Chdir(t, setupCompareFixture(t))
	silence(t)
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Review code.\nmodel: review-model\neffort: high\nx-gemini:\n  model: review-model\n  effort: high\n---\n\nReview.\n")
	const path = ".agnostic-ai/skills/review/SKILL.md"
	for _, mirror := range []bool{true, false} {
		value := "false"
		if mirror {
			value = "true"
		}
		writeFile(t, "agnostic-ai.yaml", "targets: [claude, gemini]\noutputs:\n  gemini:\n    emit-skills-as-commands: "+value+"\n")
		out := compareJSON(t, "claude", "gemini")
		for _, field := range []string{"model", "effort"} {
			r := findCompareResult(t, out, path, field, "gemini")
			want := statusUnsupported
			if mirror {
				want = statusPreserved
			}
			if r.Status != want {
				t.Errorf("%s with mirror %v: %+v, want %s", field, mirror, r, want)
			}
			if mirror && (len(r.Paths) != 1 || r.Paths[0] != ".gemini/commands/skill-review.toml") {
				t.Errorf("%s: paths %v, want command mirror", field, r.Paths)
			}
		}
	}
}

// compare reads what each spec writes, so it never walks the legacy
// folders sync sweeps. An unreadable file there must not stop it.
func TestCompare_IgnoresUnreadableFilesInLegacyCodexFolders(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs POSIX permissions enforced for this user")
	}
	dir := setupCompareFixture(t)
	locked := filepath.Join(dir, ".agents", "agents", "locked.toml")
	writeFile(t, locked, "# Generated by agnostic-ai\n")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })
	testutil.Chdir(t, dir)
	silence(t)

	if out, err := runCLI(t, "compare", "claude", "codex"); err != nil {
		t.Fatalf("compare claude codex: %v\n%s", err, out)
	}
}

func TestCompare_ServesEveryPriorStateLookupFromOneHeldCopy(t *testing.T) {
	dir := setupCompareFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := runSyncOnce(".", nil, false, false, "off", 0); err != nil {
		t.Fatal(err)
	}
	var lookups, fromDisk int
	held := func() bool {
		heldState.Lock()
		defer heldState.Unlock()
		return heldState.frame != nil && heldState.frame.state != nil
	}
	count := func() {
		lookups++
		if !held() {
			fromDisk++
		}
	}
	adapters.SetPriorMergedKeys(func(path string) []adapters.MergedKey {
		count()
		return slices.Clone(priorStateFile().Merged[path].Keys)
	})
	adapters.SetPriorOutputSum(func(path string) string {
		count()
		return priorStateFile().OutputSums[path]
	})
	t.Cleanup(func() {
		adapters.SetPriorMergedKeys(func(path string) []adapters.MergedKey {
			return slices.Clone(priorStateFile().Merged[path].Keys)
		})
		adapters.SetPriorOutputSum(func(path string) string { return priorStateFile().OutputSums[path] })
	})

	if _, err := runCompare(t, "claude", "codex"); err != nil {
		t.Fatal(err)
	}
	if lookups == 0 {
		t.Fatal("compare made no prior-state lookups; the test no longer covers the held copy")
	}
	if fromDisk > 0 {
		t.Errorf("%d of %d prior-state lookups read the state file from disk; each per-spec emit must use the copy compare holds", fromDisk, lookups)
	}
	if held() {
		t.Error("compare still holds the state file after it returns")
	}
}

func TestCompare_HeldStateReportsWhatPerEmitReadsReport(t *testing.T) {
	dir := setupCompareMCPFixture(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "targets: [claude, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/hooks/guard.yaml"), `name: guard
on: before-tool
match: shell
command: echo hook-check
timeout: 15
`)
	testutil.Chdir(t, dir)
	silence(t)
	captureLog(t)
	if err := runSyncOnce(".", nil, false, false, "off", 1); err != nil {
		t.Fatal(err)
	}
	if len(readStateFile(".").Merged) == 0 {
		t.Fatal("fixture must record merged keys, or the held state proves nothing")
	}
	cfg, bundle, err := loadProject(".")
	if err != nil {
		t.Fatal(err)
	}
	targets := []string{"claude", "codex"}
	want, err := compareEntriesAcross(cfg, bundle, targets)
	if err != nil {
		t.Fatal(err)
	}

	var asked, unheld int
	adapters.SetPriorOutputSum(func(path string) string {
		heldState.Lock()
		held := heldState.frame != nil && heldState.frame.state != nil
		heldState.Unlock()
		asked++
		if !held {
			unheld++
		}
		return priorStateFile().OutputSums[path]
	})
	t.Cleanup(func() {
		adapters.SetPriorOutputSum(func(path string) string { return priorStateFile().OutputSums[path] })
	})
	got, err := compareTargets(cfg, bundle, targets)
	if err != nil {
		t.Fatal(err)
	}
	if asked == 0 || unheld > 0 {
		t.Errorf("prior-state hook asked %d times, %d without a held state; want every ask served from one held read", asked, unheld)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("held state changed the report:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func setupCompareBuiltinFixture(t *testing.T, targets string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"agnostic-ai.yaml":            "version: 1\nbuiltins: [memory]\ntargets: " + targets + "\n",
		".agnostic-ai/AGNOSTIC_AI.md": "Root.\n",
		".agnostic-ai/rules/web.md":   "---\nname: web\nscope: apps/web\n---\n\nWeb rule.\n",
		"apps/web/.keep":              "",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func findCompareSpec(out compareOutput, name string) (compareSpec, bool) {
	for _, s := range out.Specs {
		if s.Name == name {
			return s, true
		}
	}
	return compareSpec{}, false
}

func TestCompare_LeavesOutSpecsNeitherTargetReads(t *testing.T) {
	testutil.Chdir(t, setupCompareBuiltinFixture(t, "[claude, cursor]"))
	silence(t)
	out := compareJSON(t, "claude", "cursor")

	for _, name := range []string{"gemini-memory-tiers", "kiro-memory-index", "antigravity-memory-index"} {
		if _, ok := findCompareSpec(out, name); ok {
			t.Errorf("%s is read by neither claude nor cursor, so compare must leave it out", name)
		}
	}
	if _, ok := findCompareSpec(out, "web"); !ok {
		t.Errorf("the project web rule must stay in the report: %+v", out.Specs)
	}
	text, err := runCompare(t, "claude", "cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "builtins/") || strings.Contains(text, "agnostic-ai-builtin-") {
		t.Errorf("the report must not show a built-in cache path:\n%s", text)
	}
	for _, s := range out.Specs {
		for _, f := range s.Fields {
			for _, r := range f.Results {
				if strings.Contains(r.Next, "agnostic-ai-builtin-") {
					t.Errorf("%s next step shows a cache path: %q", s.Name, r.Next)
				}
			}
		}
	}
}

func TestCompare_PointsBuiltinExclusionAtBuiltinsSetting(t *testing.T) {
	testutil.Chdir(t, setupCompareBuiltinFixture(t, "[claude, gemini]"))
	silence(t)
	out := compareJSON(t, "claude", "gemini")

	s, ok := findCompareSpec(out, "gemini-memory-tiers")
	if !ok {
		t.Fatalf("gemini reads gemini-memory-tiers, so it stays in the report: %+v", out.Specs)
	}
	if s.Path != "" {
		t.Errorf("a built-in spec has no source path, got %q", s.Path)
	}
	if s.Builtin == nil || s.Builtin.Name != "memory" {
		t.Fatalf("builtin = %+v, want name memory", s.Builtin)
	}
	var claude *compareResult
	for _, f := range s.Fields {
		for i, r := range f.Results {
			if r.Target == "claude" {
				claude = &f.Results[i]
			}
		}
	}
	if claude == nil || claude.Status != statusExcluded {
		t.Fatalf("claude result = %+v, want excluded", claude)
	}
	if !strings.Contains(claude.Next, "builtins") || !strings.Contains(claude.Next, "agnostic-ai.yaml") ||
		strings.Contains(claude.Next, "builtins/") || strings.Contains(claude.Next, "agnostic-ai-builtin-") ||
		strings.Index(claude.Next, "add a project") > strings.Index(claude.Next, "builtins") {
		t.Errorf("next step must point at the builtins setting: %q", claude.Next)
	}
	text, err := runCompare(t, "claude", "gemini")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "builtin:memory") || strings.Contains(text, "/builtins/") || strings.Contains(text, "agnostic-ai-builtin-") {
		t.Errorf("header must name the built-in, not the cache path:\n%s", text)
	}
}

func findCompareField(t *testing.T, out compareOutput, path, field string) compareField {
	t.Helper()
	for _, s := range out.Specs {
		if s.Path != path {
			continue
		}
		for _, f := range s.Fields {
			if f.Field == field {
				return f
			}
		}
	}
	t.Fatalf("no field %s %s in %+v", path, field, out.Specs)
	return compareField{}
}

// A per-target map with no key for a target is the author's choice, not
// a gap in the target.
func TestCompare_PerTargetMapWithoutTheTargetIsExcludedNotUnsupported(t *testing.T) {
	const path = ".agnostic-ai/agents/mapped.md"
	for name, tc := range map[string]struct {
		frontmatter string
		field       string
		want        compareStatus
		differs     bool
	}{
		"model map without the target":  {"model:\n  claude: opus\n", "model", statusExcluded, false},
		"effort map without the target": {"effort:\n  claude: high\n", "effort", statusExcluded, false},
		"map default reaches the target": {
			"model:\n  claude: opus\n  default: gpt-4o\n", "model", statusPreserved, false,
		},
		"native override reaches the target": {
			"model:\n  claude: opus\nx-cursor:\n  model: gpt-4o\n", "model", statusPreserved, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "targets: [claude, cursor]\n")
			writeFile(t, path, "---\nname: mapped\ndescription: x\n"+tc.frontmatter+"---\n\nbody\n")
			out := compareJSON(t, "claude", "cursor")
			r := findCompareResult(t, out, path, tc.field, "cursor")
			if r.Status != tc.want {
				t.Errorf("cursor %s: %+v, want %s", tc.field, r, tc.want)
			}
			if tc.want == statusExcluded && !strings.Contains(r.Reason, "the spec sets no "+tc.field+" for cursor") {
				t.Errorf("cursor %s: reason %q must name the missing key", tc.field, r.Reason)
			}
			if f := findCompareField(t, out, path, tc.field); f.Differs != tc.differs {
				t.Errorf("%s differs = %v, want %v: %+v", tc.field, f.Differs, tc.differs, f)
			}
			if out.Differences != 0 {
				t.Errorf("differences = %d, want 0: %+v", out.Differences, out.Specs)
			}
		})
	}
}

// A rule that loads on every file anyway loses nothing when the target
// writes no alwaysApply key, so the row must not read as a loss.
func TestCompare_FieldThatChangesNoOutputIsNotUnsupported(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	const path = ".agnostic-ai/rules/style.md"
	writeFile(t, "agnostic-ai.yaml", "targets: [claude, cursor]\n")
	writeFile(t, path, "---\nname: style\ndescription: General style.\nalwaysApply: true\n---\n\n- Short sentences.\n")
	out := compareJSON(t, "claude", "cursor")
	for _, target := range []string{"claude", "cursor"} {
		if r := findCompareResult(t, out, path, "alwaysApply", target); r.Status == statusUnsupported {
			t.Errorf("%s alwaysApply: %+v, must not be unsupported", target, r)
		}
	}
	r := findCompareResult(t, out, path, "alwaysApply", "claude")
	if r.Status != statusUnknown || r.Reason != "the output is the same without this field" {
		t.Errorf("claude alwaysApply: %+v, want unknown with the same-output reason", r)
	}
}

// The help names each result the way the report prints it.
func TestCompare_HelpListsEveryStatusAsPrinted(t *testing.T) {
	help, err := runCompare(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []compareStatus{statusPreserved, statusTranslated, statusUnsupported, statusExcluded, statusUnknown} {
		if !strings.Contains(help, "\n  "+fmt.Sprintf("%-11s", status)+"  ") {
			t.Errorf("help has no legend line for %q:\n%s", status, help)
		}
	}
	for _, stale := range []string{"drops", "never receives"} {
		if strings.Contains(help, stale) {
			t.Errorf("help uses %q, which the report never prints:\n%s", stale, help)
		}
	}
}

func TestCompare_SummaryLineAgreesWithItsCounts(t *testing.T) {
	for _, tc := range []struct {
		fields, differences int
		want                string
	}{
		{1, 1, "1 of 1 field differs between claude and cursor"},
		{1, 0, "0 of 1 field differ between claude and cursor"},
		{3, 1, "1 of 3 fields differs between claude and cursor"},
		{3, 2, "2 of 3 fields differ between claude and cursor"},
		{3, 0, "0 of 3 fields differ between claude and cursor"},
	} {
		var buf bytes.Buffer
		writeCompareReport(&buf, compareOutput{
			Targets:     []string{"claude", "cursor"},
			Specs:       []compareSpec{{Kind: "agent", Name: "a", Path: ".agnostic-ai/agents/a.md"}},
			Fields:      tc.fields,
			Differences: tc.differences,
		})
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if got := lines[len(lines)-1]; got != tc.want {
			t.Errorf("summary = %q, want %q", got, tc.want)
		}
	}
}

// An omitted map entry is not a difference only when the other target
// carries the value it was given. A target that drops its value is a loss.
func TestCompare_PerTargetMapGapStillCountsWhenTheOtherTargetLosesItsValue(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	const path = ".agnostic-ai/agents/mapped.md"
	writeFile(t, "agnostic-ai.yaml", "targets: [claude, copilot]\n")
	writeFile(t, path, "---\nname: mapped\ndescription: x\neffort:\n  copilot: high\n---\n\nbody\n")
	out := compareJSON(t, "copilot", "claude")
	if r := findCompareResult(t, out, path, "effort", "claude"); r.Status != statusExcluded {
		t.Errorf("claude effort: %+v, want excluded", r)
	}
	if r := findCompareResult(t, out, path, "effort", "copilot"); r.Status != statusUnsupported {
		t.Fatalf("copilot effort: %+v, want unsupported", r)
	}
	if f := findCompareField(t, out, path, "effort"); !f.Differs || out.Differences != 1 {
		t.Errorf("a lost effort must count (differences %d): %+v", out.Differences, f)
	}
}

// `x-<target>: {model: null}` deletes the model the map's default would
// give the target, so the spec withholds it there too.
func TestCompare_NullOverrideOfAMapDefaultIsExcluded(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	const path = ".agnostic-ai/agents/mapped.md"
	writeFile(t, "agnostic-ai.yaml", "targets: [claude, cursor]\n")
	writeFile(t, path, "---\nname: mapped\ndescription: x\nmodel:\n  default: gpt-4o\nx-cursor:\n  model: null\n---\n\nbody\n")
	out := compareJSON(t, "claude", "cursor")
	if r := findCompareResult(t, out, path, "model", "claude"); r.Status != statusPreserved {
		t.Fatalf("claude model: %+v, want preserved", r)
	}
	r := findCompareResult(t, out, path, "model", "cursor")
	if r.Status != statusExcluded || r.Reason != "the spec sets no model for cursor" {
		t.Errorf("cursor model: %+v, want excluded by the spec", r)
	}
	if f := findCompareField(t, out, path, "model"); f.Differs || out.Differences != 0 {
		t.Errorf("a deleted model must not count (differences %d): %+v", out.Differences, f)
	}
}
