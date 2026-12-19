package ellipsis

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const reviewFile = ".ellipsis/code-review.yaml"

func reviewer(extra map[string]any) map[string]any {
	r := map[string]any{
		"name":    "project-review",
		"harness": harness("claude_code", "claude-opus-5-5"),
	}
	maps.Copy(r, extra)
	return r
}

func harness(kind, model string) map[string]any {
	return map[string]any{"type": kind, "model": model}
}

func settings(x map[string]any) spec.Entry {
	return spec.Entry{Kind: spec.KindSettings, Name: "ellipsis", Path: "settings/ellipsis.yaml", Meta: map[string]any{"x-ellipsis": x}}
}

func review(name, scope, body string) spec.Entry {
	e := spec.Entry{Kind: spec.KindReview, Name: name, Path: "reviews/" + name + ".md", Body: body}
	if scope != "" {
		e.Meta = map[string]any{"scope": scope}
	}
	return e
}

func emitBundle(t *testing.T, notes *emit.Notes, cfg *config.Config, entries ...spec.Entry) error {
	t.Helper()
	return New().Emit(emit.NewSession(notes), spec.NewBundle(entries), cfg, false)
}

// promptOf returns the reviewer prompt of a generated file.
func promptOf(t *testing.T, file string) string {
	t.Helper()
	var doc struct {
		Reviewers []map[string]any `yaml:"reviewers"`
	}
	if err := yaml.Unmarshal([]byte(file), &doc); err != nil || len(doc.Reviewers) != 1 {
		t.Fatalf("parse generated file: %v\n%s", err, file)
	}
	if p, ok := doc.Reviewers[0]["prompt"].(string); ok {
		return p
	}
	t.Fatalf("no prompt in:\n%s", file)
	return ""
}

func TestEmit_RendersRootAndScopedGuidanceIntoOneReviewer(t *testing.T) {
	testutil.TempCwd(t)
	err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{},
		review("general", "", "Flag any handler that talks to the database directly."),
		review("contracts", "services/api", "Reject a change that removes a field of a public response."),
		settings(map[string]any{
			"pull_requests": map[string]any{"draft": false},
			"reviewer":      reviewer(nil),
			"budget":        map[string]any{"session": 3},
		}))
	if err != nil {
		t.Fatal(err)
	}
	want := header.Line(header.FormatYAML) + `ellipsis:
  kind: code_review
  name: code-review
pull_requests:
  draft: false
reviewers:
  - name: project-review
    harness:
      type: claude_code
      model: claude-opus-5-5
    prompt: |-
      Flag any handler that talks to the database directly.

      ## Checks for changes under services/api/

      Apply the checks in this section only when the pull request changes a file under ` + "`services/api/`" + `. Skip them otherwise.

      Reject a change that removes a field of a public response.
budget:
  session: 3
`
	if got := adaptertest.ReadFile(t, reviewFile); got != want {
		t.Errorf("code-review.yaml mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

func TestEmit_ScopedChecksStayConditional(t *testing.T) {
	testutil.TempCwd(t)
	err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{},
		review("api", "services/api", "API check."),
		review("web", "./services/web/", "Web check."),
		review("nested", "services/api/v2", "V2 check."),
		settings(map[string]any{"reviewer": reviewer(nil)}))
	if err != nil {
		t.Fatal(err)
	}
	got := promptOf(t, adaptertest.ReadFile(t, reviewFile))
	for _, scope := range []string{"services/api/", "services/api/v2/", "services/web/"} {
		section := "## Checks for changes under " + scope + "\n\nApply the checks in this section only when the pull request changes a file under `" + scope + "`. Skip them otherwise."
		if !strings.Contains(got, section) {
			t.Errorf("missing conditional section for %s:\n%s", scope, got)
		}
	}
	if strings.Index(got, "API check.") > strings.Index(got, "V2 check.") || strings.Index(got, "V2 check.") > strings.Index(got, "Web check.") {
		t.Errorf("scoped sections are not in sorted scope order:\n%s", got)
	}
	if file := adaptertest.ReadFile(t, reviewFile); strings.Count(file, "reviewers:") != 1 || strings.Count(file, "  - name:") != 1 {
		t.Errorf("scoped guidance must stay inside one reviewer:\n%s", file)
	}
}

func TestEmit_ScopedOnlyGuidanceHasNoUnconditionalText(t *testing.T) {
	testutil.TempCwd(t)
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{},
		review("api", "services/api", "API check."),
		settings(map[string]any{"reviewer": reviewer(nil)})); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, reviewFile)
	if !strings.Contains(got, "    prompt: |-\n      ## Checks for changes under services/api/\n") {
		t.Errorf("prompt should open with the conditional section:\n%s", got)
	}
}

func TestEmit_EscapingScopeIsSkipped(t *testing.T) {
	testutil.TempCwd(t)
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{},
		review("root", "", "Root check."),
		review("bad", "../outside", "Outside check."),
		settings(map[string]any{"reviewer": reviewer(nil)})); err != nil {
		t.Fatal(err)
	}
	if got := adaptertest.ReadFile(t, reviewFile); strings.Contains(got, "Outside check.") {
		t.Errorf("a scope outside the project must not reach the file:\n%s", got)
	}
}

func TestEmit_OutputOverrideMovesTheFile(t *testing.T) {
	dir := testutil.TempCwd(t)
	cfg := &config.Config{Outputs: map[string]config.Output{"ellipsis": {ReviewFile: "ci/ellipsis.yaml"}}}
	if err := emitBundle(t, emit.NewNotes(io.Discard), cfg, review("r", "", "Check."), settings(map[string]any{"reviewer": reviewer(nil)})); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(adaptertest.ReadFile(t, "ci/ellipsis.yaml"), "Check.") {
		t.Error("override file lacks the review")
	}
	if _, err := os.Stat(filepath.Join(dir, reviewFile)); !os.IsNotExist(err) {
		t.Errorf("default path must stay empty when the override is set (%v)", err)
	}
}

func TestEmit_TargetFilterKeepsAReviewOutOfTheFile(t *testing.T) {
	testutil.TempCwd(t)
	only := review("cursor-only", "", "Cursor only.")
	only.Meta = map[string]any{"targets": []any{"cursor"}}
	both := review("shared", "", "Shared check.")
	b := spec.NewBundle([]spec.Entry{only, both, settings(map[string]any{"reviewer": reviewer(nil)})}).For("ellipsis")
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, reviewFile)
	if strings.Contains(got, "Cursor only.") || !strings.Contains(got, "Shared check.") {
		t.Errorf("target filter not honored:\n%s", got)
	}
}

func TestEmit_NoReviewsWritesNothingAndSaysNothing(t *testing.T) {
	dir := testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	if err := emitBundle(t, notes, &config.Config{}, settings(map[string]any{"reviewer": reviewer(nil)})); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if paths := testutil.WalkRel(t, dir); len(paths) != 0 {
		t.Errorf("no reviews must write no file, got %v", paths)
	}
	if buf.Len() != 0 {
		t.Errorf("no reviews must raise no note, got:\n%s", buf)
	}
}

func TestEmit_NeverInfersAReviewerFromAnAgent(t *testing.T) {
	dir := testutil.TempCwd(t)
	agent := spec.Entry{Kind: spec.KindAgent, Name: "reviewer", Path: "agents/reviewer.md", Body: "Review code.",
		Meta: map[string]any{"model": "claude-opus-5-5"}}
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, agent, review("r", "", "Check.")); err != nil {
		t.Fatal(err)
	}
	if paths := testutil.WalkRel(t, dir); len(paths) != 0 {
		t.Errorf("an agent spec must not become a reviewer, got %v", paths)
	}
}

func TestEmit_WritesNoOutputBlockUnlessConfigured(t *testing.T) {
	testutil.TempCwd(t)
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, review("r", "", "Check."), settings(map[string]any{"reviewer": reviewer(nil)})); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, reviewFile)
	for _, absent := range []string{"output:", "approve", "pull_requests:", "budget:"} {
		if strings.Contains(got, absent) {
			t.Errorf("%q must come only from explicit x-ellipsis settings:\n%s", absent, got)
		}
	}
}

func TestEmit_OutputBlockIsCopiedAndNotedAsIgnored(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	x := map[string]any{
		"reviewer": reviewer(nil),
		"output":   map[string]any{"on_pass": "approve", "on_fail": "request_changes", "summary": true},
	}
	if err := emitBundle(t, notes, &config.Config{OnUnsupported: "error"}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatalf("an output block must not stop the sync: %v", err)
	}
	notes.FlushCoverageNotes()
	want := "output:\n  on_fail: request_changes\n  on_pass: approve\n  summary: true\n"
	if got := adaptertest.ReadFile(t, reviewFile); !strings.Contains(got, want) {
		t.Errorf("output block not copied as written:\n%s", got)
	}
	if out := buf.String(); !strings.Contains(out, "x-ellipsis.output") || !strings.Contains(out, "ignores") || !strings.Contains(out, "combine") {
		t.Errorf("note should say Ellipsis ignores x-ellipsis.output and point at combine, got:\n%s", out)
	}
}

func TestEmit_RejectedKeysUnderCombineAndRecheckAreCopiedAndNoted(t *testing.T) {
	for _, block := range []string{"combine", "recheck"} {
		t.Run(block, func(t *testing.T) {
			testutil.TempCwd(t)
			notes, buf := adaptertest.NewNotes()
			x := map[string]any{
				"reviewer": reviewer(nil),
				block:      map[string]any{"harness": harness("codex", "gpt-6-sol"), "comments": map[string]any{"max": 3}, "name": "n", "paths": []any{"src/**"}},
			}
			if err := emitBundle(t, notes, &config.Config{}, review("r", "", "Check."), settings(x)); err != nil {
				t.Fatalf("rejected keys under %s must not stop the sync by default: %v", block, err)
			}
			notes.FlushCoverageNotes()
			got := adaptertest.ReadFile(t, reviewFile)
			for _, key := range []string{"comments:", "paths:", `name: "n"`} {
				if !strings.Contains(got, key) {
					t.Errorf("%s not copied as written:\n%s", key, got)
				}
			}
			if out := buf.String(); strings.Count(out, "x-ellipsis."+block+" sets") != 1 || !strings.Contains(out, "name, paths, comments") || !strings.Contains(out, "fails its sync") {
				t.Errorf("want one note naming name, paths, comments for %s, got:\n%s", block, out)
			}
		})
	}
}

func TestEmit_RejectedKeysUnderCombineFailInErrorMode(t *testing.T) {
	testutil.TempCwd(t)
	x := map[string]any{
		"reviewer": reviewer(nil),
		"combine":  map[string]any{"harness": harness("codex", "gpt-6-sol"), "name": "n"},
		"recheck":  map[string]any{"harness": harness("codex", "gpt-6-sol"), "comments": map[string]any{"max": 3}},
	}
	err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{OnUnsupported: "error"}, review("r", "", "Check."), settings(x))
	if err == nil || !strings.Contains(err.Error(), "x-ellipsis.combine sets name") || !strings.Contains(err.Error(), "x-ellipsis.recheck sets comments") {
		t.Fatalf("error mode should name the keys, got %v", err)
	}
}

func TestEmit_RejectedKeysAreSilentInSilentMode(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	x := map[string]any{"reviewer": reviewer(nil), "combine": map[string]any{"harness": harness("codex", "gpt-6-sol"), "paths": []any{"a"}}}
	if err := emitBundle(t, notes, &config.Config{OnUnsupported: "silent"}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if buf.Len() != 0 {
		t.Errorf("silent mode must print nothing, got:\n%s", buf.String())
	}
}

func TestEmit_NoCommentsNoteWithoutCommentsKey(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	x := map[string]any{"reviewer": reviewer(nil), "combine": map[string]any{"environment": "e"}}
	if err := emitBundle(t, notes, &config.Config{}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "comments") {
		t.Errorf("no comments key, no note, got:\n%s", buf.String())
	}
}

func TestEmit_NoteIsSilentWithoutOutputBlock(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	if err := emitBundle(t, notes, &config.Config{}, review("r", "", "Check."), settings(map[string]any{"reviewer": reviewer(nil)})); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "output") {
		t.Errorf("no output block, no note, got:\n%s", buf.String())
	}
}

func TestEmit_WritesCombineAfterReviewersAndBeforeBudget(t *testing.T) {
	testutil.TempCwd(t)
	x := map[string]any{
		"reviewer": reviewer(nil),
		"budget":   map[string]any{"session": 3},
		"combine": map[string]any{
			"prompt":      "Approve at 2 or less.\nRequest changes at 5 or more.\n",
			"harness":     map[string]any{"model": "claude-opus-5-5", "effort": "high", "type": "claude_code"},
			"permissions": map[string]any{"github": "read_only"},
		},
	}
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatal(err)
	}
	want := header.Line(header.FormatYAML) + `ellipsis:
  kind: code_review
  name: code-review
reviewers:
  - name: project-review
    harness:
      type: claude_code
      model: claude-opus-5-5
    prompt: Check.
combine:
  harness:
    type: claude_code
    model: claude-opus-5-5
    effort: high
  prompt: |
    Approve at 2 or less.
    Request changes at 5 or more.
  permissions:
    github: read_only
budget:
  session: 3
`
	if got := adaptertest.ReadFile(t, reviewFile); got != want {
		t.Errorf("mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

func TestEmit_KeepsNativeReviewerFieldsInNativeOrder(t *testing.T) {
	testutil.TempCwd(t)
	x := map[string]any{
		"ellipsis": map[string]any{"name": "nightly-review"},
		"reviewer": map[string]any{
			"comments":    map[string]any{"max": 5},
			"permissions": map[string]any{"github": map[string]any{"permissions": "read_only"}},
			"environment": "api-environment",
			"harness":     harness("codex", "gpt-6-sol"),
			"paths":       []any{"services/**"},
			"name":        "project-review",
			"budget":      map[string]any{"session": 5},
		},
	}
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatal(err)
	}
	want := header.Line(header.FormatYAML) + `ellipsis:
  kind: code_review
  name: nightly-review
reviewers:
  - name: project-review
    paths:
      - services/**
    harness:
      type: codex
      model: gpt-6-sol
    prompt: Check.
    environment: api-environment
    permissions:
      github:
        permissions: read_only
    budget:
      session: 5
    comments:
      max: 5
`
	if got := adaptertest.ReadFile(t, reviewFile); got != want {
		t.Errorf("mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

func TestEmit_LaterSettingsSpecReplacesEachTopLevelBlock(t *testing.T) {
	testutil.TempCwd(t)
	first := settings(map[string]any{"reviewer": reviewer(nil), "budget": map[string]any{"session": 3}})
	second := settings(map[string]any{"budget": map[string]any{"session": 9}})
	second.Name = "later"
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, review("r", "", "Check."), first, second); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, reviewFile)
	if !strings.Contains(got, "budget:\n  session: 9\n") || !strings.Contains(got, "project-review") {
		t.Errorf("later spec must win per key and keep the others:\n%s", got)
	}
}

func TestEmit_DryRunWritesNothing(t *testing.T) {
	dir := testutil.TempCwd(t)
	b := spec.NewBundle([]spec.Entry{review("r", "", "Check."), settings(map[string]any{"reviewer": reviewer(nil)})})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, &config.Config{}, true); err != nil {
		t.Fatal(err)
	}
	if paths := testutil.WalkRel(t, dir); len(paths) != 0 {
		t.Errorf("dry run wrote %v", paths)
	}
}

func TestEmit_NameIsRegistered(t *testing.T) {
	if New().Name() != "ellipsis" {
		t.Errorf("Name() = %q", New().Name())
	}
	got := New().Capabilities()
	want := []spec.Kind{spec.KindSettings, spec.KindReview, spec.KindEnvironment, spec.KindMCP}
	if len(got) != len(want) {
		t.Fatalf("Capabilities() = %v, want %v", got, want)
	}
	for _, k := range want {
		if !slices.Contains(got, k) {
			t.Errorf("Capabilities() = %v lacks %s", got, k)
		}
	}
}

func TestEmit_PassesThroughEveryEllipsisBlockKey(t *testing.T) {
	testutil.TempCwd(t)
	x := map[string]any{
		"reviewer": reviewer(nil),
		"ellipsis": map[string]any{
			"name":        "api-review",
			"description": "Review the API",
			"enabled":     false,
			"metadata":    map[string]any{"team": "api"},
		},
	}
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatal(err)
	}
	want := "ellipsis:\n  kind: code_review\n  name: api-review\n  description: Review the API\n  enabled: false\n  metadata:\n    team: api\nreviewers:\n"
	if got := adaptertest.ReadFile(t, reviewFile); !strings.Contains(got, want) {
		t.Errorf("ellipsis block not written as set:\n%s", got)
	}
}

func TestEmit_WritesAnAntigravityReviewer(t *testing.T) {
	testutil.TempCwd(t)
	x := map[string]any{"reviewer": map[string]any{
		"name":    "project-review",
		"harness": harness("antigravity", "gemini-4-argon"),
	}}
	if err := emitBundle(t, emit.NewNotes(io.Discard), &config.Config{}, review("r", "", "Check."), settings(x)); err != nil {
		t.Fatal(err)
	}
	want := header.Line(header.FormatYAML) + `ellipsis:
  kind: code_review
  name: code-review
reviewers:
  - name: project-review
    harness:
      type: antigravity
      model: gemini-4-argon
    prompt: Check.
`
	if got := adaptertest.ReadFile(t, reviewFile); got != want {
		t.Errorf("mismatch\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}
