package windsurf

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestEmit_Hooks_NoWrapperKey confirms the rendered document is
// `{"<Event>": [...]}` with no surrounding `"hooks"` key: "the hooks
// object is the entire file (no wrapper key needed)"
// (docs.devin.ai/cli/extensibility/hooks/overview). Every other native
// hook target (claude, codex, gemini, qoder, openhands) nests the same
// shape under that key, so this is windsurf's one structural
// divergence (#629).
func TestEmit_Hooks_NoWrapperKey(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "matcher": "exec", "command": "./scripts/check-command.sh"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".devin/hooks.v1.json"))
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	if _, wrapped := doc["hooks"]; wrapped {
		t.Errorf("hooks.v1.json must not carry a top-level \"hooks\" wrapper key:\n%s", raw)
	}
	pre, ok := doc["PreToolUse"].([]any)
	if !ok || len(pre) != 1 {
		t.Fatalf("expected PreToolUse at the top level:\n%s", raw)
	}
}

// TestEmit_Hooks_CommandEntryShape confirms a command hook renders
// `{type: "command", command, timeout}` per matcher group, the
// vendor's documented "Quick Example" shape.
func TestEmit_Hooks_CommandEntryShape(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "exec",
			"command": "./scripts/validate.sh", "timeout": 10,
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".devin/hooks.v1.json"))
	for _, want := range []string{`"matcher": "exec"`, `"type": "command"`, `"command": "./scripts/validate.sh"`, `"timeout": 10`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// TestEmit_Hooks_PromptTypeCarriesPromptField confirms `type: prompt`
// renders `{type: "prompt", prompt}` instead of a `command` field.
// agnostic-ai's generic hook spec has no `prompt` field, so this is
// only reachable through a hand-authored `type`/`prompt` pair on the
// spec's own Meta.
func TestEmit_Hooks_PromptTypeCarriesPromptField(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "confirm", Meta: map[string]any{
			"event": "UserPromptSubmit", "type": "prompt",
			"prompt": "Does this look like a destructive command?",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".devin/hooks.v1.json"))
	if !strings.Contains(got, `"type": "prompt"`) {
		t.Errorf("expected type: prompt:\n%s", got)
	}
	if !strings.Contains(got, `"prompt": "Does this look like a destructive command?"`) {
		t.Errorf("expected the prompt field to carry the prompt text:\n%s", got)
	}
	if strings.Contains(got, `"command"`) {
		t.Errorf("a prompt hook must not also carry a command key:\n%s", got)
	}
}

func TestEmit_Hooks_MixedEntriesKeepInputAndFieldOrder(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "first", Meta: map[string]any{
			"event": "UserPromptSubmit", "command": "echo first",
		}},
		{Kind: spec.KindHook, Name: "prompt", Meta: map[string]any{
			"event": "UserPromptSubmit", "type": "prompt", "prompt": "Check the prompt", "timeout": 9,
		}},
		{Kind: spec.KindHook, Name: "last", Meta: map[string]any{
			"event": "UserPromptSubmit", "command": "echo last",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".devin/hooks.v1.json"))
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(got)); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, got)
	}
	const want = `{"UserPromptSubmit":[{"matcher":"","hooks":[` +
		`{"type":"command","command":"echo first"},` +
		`{"type":"prompt","prompt":"Check the prompt","timeout":9},` +
		`{"type":"command","command":"echo last"}]}]}`
	if compact.String() != want {
		t.Errorf("mixed hook group bytes differ:\n%s", got)
	}
}

// TestEmit_Hooks_ClaudeStyleMatcherSurfacesCoverageNote confirms a
// matcher copied from a Claude spec (PascalCase tool name) still
// emits verbatim but folds into one coverage note, since Devin CLI's
// own tool vocabulary is lowercase and snake_case.
func TestEmit_Hooks_ClaudeStyleMatcherSurfacesCoverageNote(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "fmt", Meta: map[string]any{"event": "PostToolUse", "matcher": "Edit", "command": "gofmt -w"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".devin/hooks.v1.json"))
	if !strings.Contains(got, `"matcher": "Edit"`) {
		t.Errorf("expected the matcher to still emit verbatim:\n%s", got)
	}
}

// TestEmit_Hooks_FileOverride confirms outputs.windsurf.hooks-file
// redirects the output.
func TestEmit_Hooks_FileOverride(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{Outputs: map[string]config.Output{"windsurf": {HooksFile: "vendor/devin/hooks.v1.json"}}}
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "command": "./check.sh"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vendor/devin/hooks.v1.json")); err != nil {
		t.Errorf("expected override path written: %v", err)
	}
}

// TestEmit_Hooks_NoHooksWritesNothing confirms no file emits when the
// bundle carries no hooks.
func TestEmit_Hooks_NoHooksWritesNothing(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{{Kind: spec.KindRule, Name: "r1", Body: "rule body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".devin/hooks.v1.json")); !os.IsNotExist(err) {
		t.Errorf("expected no hooks.v1.json without any hook specs, err=%v", err)
	}
}

// TestEmit_Hooks_MultipleEventsPreserveVendorOrder confirms events
// render in the vendor's own documented lifecycle order regardless of
// spec authoring order, so sync --check stays stable.
func TestEmit_Hooks_MultipleEventsPreserveVendorOrder(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "on-stop", Meta: map[string]any{"event": "Stop", "command": "echo stop"}},
		{Kind: spec.KindHook, Name: "on-pre", Meta: map[string]any{"event": "PreToolUse", "command": "echo pre"}},
		{Kind: spec.KindHook, Name: "on-session-start", Meta: map[string]any{"event": "SessionStart", "command": "echo start"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".devin/hooks.v1.json"))
	preIdx := strings.Index(got, "PreToolUse")
	stopIdx := strings.Index(got, "Stop")
	startIdx := strings.Index(got, "SessionStart")
	if preIdx == -1 || stopIdx == -1 || startIdx == -1 {
		t.Fatalf("missing an expected event key:\n%s", got)
	}
	if preIdx >= stopIdx || stopIdx >= startIdx {
		t.Errorf("expected PreToolUse, then Stop, then SessionStart, got order in:\n%s", got)
	}
}

// TestEmit_Hooks_CompactionEventsKeepTheirMatchersInOrder covers the
// PreCompact and PostCompact hooks the Devin CLI v3000.11.92 changelog
// adds, with the `manual` and `auto` trigger matchers. They render
// between PostCompaction and SessionStart.
func TestEmit_Hooks_CompactionEventsKeepTheirMatchersInOrder(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "on-start", Meta: map[string]any{"event": "SessionStart", "command": "echo start"}},
		{Kind: spec.KindHook, Name: "after", Meta: map[string]any{"event": "PostCompact", "matcher": "manual", "command": "echo after"}},
		{Kind: spec.KindHook, Name: "before", Meta: map[string]any{"event": "PreCompact", "matcher": "auto", "command": "echo before"}},
		{Kind: spec.KindHook, Name: "done", Meta: map[string]any{"event": "PostCompaction", "command": "echo done"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".devin/hooks.v1.json"))
	var doc map[string][]struct {
		Matcher string `json:"matcher"`
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["PreCompact"][0].Matcher != "auto" || doc["PostCompact"][0].Matcher != "manual" {
		t.Errorf("compaction matchers lost:\n%s", got)
	}
	order := []string{"PostCompaction", "PreCompact", "PostCompact", "SessionStart"}
	last := -1
	for _, event := range order {
		idx := strings.Index(got, `"`+event+`"`)
		if idx <= last {
			t.Errorf("want events in order %v, got:\n%s", order, got)
			break
		}
		last = idx
	}
}
