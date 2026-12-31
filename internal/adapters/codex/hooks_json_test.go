package codex

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Two hook specs that share an event + command but declare different
// matcher pipe-sets must collapse into a single entry whose matcher is
// the deduplicated union. Codex CLI does not internally dedupe duplicate
// handlers, so two near-equivalent specs would otherwise fire the same
// script twice on overlapping events.
func TestEmit_HooksJSON_UnionsMatchersForSameEventCommand(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindHook, Name: "h1",
			Meta: map[string]any{
				"event":   "PostToolUse",
				"matcher": "apply_patch|Edit|Write",
				"command": ".codex/hooks/format-php.sh",
			},
		},
		{
			Kind: spec.KindHook, Name: "h2",
			Meta: map[string]any{
				"event":   "PostToolUse",
				"matcher": "Edit|Write",
				"command": ".codex/hooks/format-php.sh",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	post, ok := doc["hooks"].(map[string]any)["PostToolUse"].([]any)
	if !ok {
		t.Fatalf("missing PostToolUse array in:\n%s", raw)
	}
	if len(post) != 1 {
		t.Fatalf("expected 1 dedup'd matcher group, got %d:\n%s", len(post), raw)
	}
	group := post[0].(map[string]any)
	matcher, _ := group["matcher"].(string)
	wantSegments := []string{"Edit", "Write", "apply_patch"}
	for _, seg := range wantSegments {
		if !strings.Contains(matcher, seg) {
			t.Errorf("union matcher missing %q in %q", seg, matcher)
		}
	}
	// Segments must appear exactly once each — no duplicates from the
	// two source specs.
	for _, seg := range wantSegments {
		if strings.Count(matcher, seg) != 1 {
			t.Errorf("matcher segment %q duplicated in union: %q", seg, matcher)
		}
	}
}

// Identical event + matcher + command triples collapse to a single
// entry (literal dedupe).
func TestEmit_HooksJSON_DropsIdenticalDuplicates(t *testing.T) {
	dir := testutil.TempCwd(t)

	dup := spec.Entry{
		Kind: spec.KindHook,
		Name: "fmt",
		Meta: map[string]any{
			"event":   "PostToolUse",
			"matcher": "Edit",
			"command": "echo dup",
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{dup, dup}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if strings.Count(string(raw), `"command": "export AGNOSTIC_AI_TARGET=codex; echo dup"`) != 1 {
		t.Errorf("expected single command entry after dedupe, got:\n%s", raw)
	}
}

// Per-hook timeout + statusMessage land in the emitted entry so the
// metadata Claude carries survives a cross-tool sync to codex.
func TestEmit_HooksJSON_PreservesTimeoutAndStatusMessage(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindHook, Name: "h",
			Meta: map[string]any{
				"event":         "PostToolUse",
				"matcher":       "Edit",
				"command":       "echo go",
				"timeout":       45,
				"statusMessage": "running",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	for _, want := range []string{`"timeout": 45`, `"statusMessage": "running"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q in:\n%s", want, raw)
		}
	}
}

// config.toml no longer carries hook sections; they live in hooks.json.
// A bundle of hooks + no MCPs + no first-class config produces no
// config.toml file at all.
func TestEmit_HooksJSON_HooksMoveOutOfConfigToml(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindHook, Name: "h",
			Meta: map[string]any{
				"event":   "PostToolUse",
				"matcher": "Edit",
				"command": "echo go",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/hooks.json")); err != nil {
		t.Errorf("expected hooks.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/config.toml")); !os.IsNotExist(err) {
		t.Errorf("config.toml should not be emitted for hook-only bundles, got: %v", err)
	}
}

// Regression for #266: matcher pipe-segment order is preserved as
// authored, not alphabetized. `Bash|apply_patch|Edit|Write` (the form
// shipped by codex out of the box) must round-trip byte-stable.
func TestEmit_HooksJSON_PreservesMatcherTokenOrder(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindHook, Name: "h",
			Meta: map[string]any{
				"event":   "PreToolUse",
				"matcher": "Bash|apply_patch|Edit|Write",
				"command": "echo go",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if !strings.Contains(string(raw), `"matcher": "Bash|apply_patch|Edit|Write"`) {
		t.Errorf("expected matcher order preserved, got:\n%s", raw)
	}
}

// outputs.codex.hooks-file relocates the emitted file.
func TestEmit_HooksJSON_HonorsHooksFileOverride(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{Outputs: map[string]config.Output{
		"codex": {HooksFile: "vendor/codex.hooks.json"},
	}}
	entries := []spec.Entry{
		{
			Kind: spec.KindHook, Name: "h",
			Meta: map[string]any{
				"event": "PostToolUse", "matcher": "Edit", "command": "echo go",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vendor/codex.hooks.json")); err != nil {
		t.Errorf("expected override path written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/hooks.json")); !os.IsNotExist(err) {
		t.Errorf("expected default path skipped when override set, got: %v", err)
	}
}

// commandWindows is Codex's optional Windows command override; it must
// land on the emitted hook entry.
func TestEmit_HookCommandWindowsPropagates(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "h1", Meta: map[string]any{
			"event":          "PreToolUse",
			"command":        "check.sh",
			"commandWindows": "check.ps1",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"commandWindows": "check.ps1"`) {
		t.Errorf("commandWindows missing in hooks.json:\n%s", got)
	}
}

// learn.chatgpt.com/docs/hooks documents additionalContextLimit (token
// threshold for model visibility) alongside type/command/timeout/
// statusMessage/commandWindows/matcher. See #533.
func TestEmit_HookAdditionalContextLimitPropagates(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "h1", Meta: map[string]any{
			"event":                  "PostToolUse",
			"command":                "lint.sh",
			"additionalContextLimit": 2000,
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"additionalContextLimit": 2000`) {
		t.Errorf("additionalContextLimit missing in hooks.json:\n%s", got)
	}
}

func TestEmit_HookAdditionalContextLimitZeroPropagates(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{{Kind: spec.KindHook, Name: "h1", Meta: map[string]any{
		"event":                  "PostToolUse",
		"command":                "lint.sh",
		"additionalContextLimit": 0,
	}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"additionalContextLimit": 0`) {
		t.Errorf("explicit zero additionalContextLimit missing in hooks.json:\n%s", got)
	}
}

// learn.chatgpt.com/docs/hooks documents async ("Set async to true to
// run a command hook in the background while Codex continues") as the
// seventh command-hook field, alongside type/command/timeout/
// statusMessage/commandWindows/additionalContextLimit. See #636.
func TestEmit_HookAsyncPropagates(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "h1", Meta: map[string]any{
			"event":   "PostToolUse",
			"command": "lint.sh",
			"async":   true,
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"async": true`) {
		t.Errorf("async missing in hooks.json:\n%s", got)
	}
}

// learn.chatgpt.com/docs/hooks documents an MCP tool hook as
// `{type: "mcp_tool", server, tool, input, timeout, statusMessage}`.
// Before this, buildHooksJSON wrote `Type: "command"` unconditionally,
// so such a hook carried no `command` and emit.HookCommands returned
// nothing: the entry silently disappeared from hooks.json rather than
// emitting the wrong shape (target-audit 2026-09-08, #693).
func TestEmit_HooksJSON_MCPToolHook(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindHook, Name: "scan-patch",
			Meta: map[string]any{
				"event":         "PostToolUse",
				"matcher":       "Write|Edit",
				"type":          "mcp_tool",
				"server":        "scanner",
				"tool":          "scan_patch",
				"input":         map[string]any{"patch": "${tool_input.command}"},
				"timeout":       30,
				"statusMessage": "Scanning edited files",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	post, ok := doc["hooks"].(map[string]any)["PostToolUse"].([]any)
	if !ok || len(post) != 1 {
		t.Fatalf("expected 1 PostToolUse matcher group, got:\n%s", raw)
	}
	group := post[0].(map[string]any)
	hooks, _ := group["hooks"].([]any)
	if len(hooks) != 1 {
		t.Fatalf("expected 1 hook entry, got %d:\n%s", len(hooks), raw)
	}
	entry := hooks[0].(map[string]any)
	if entry["type"] != "mcp_tool" {
		t.Errorf("type = %v, want mcp_tool", entry["type"])
	}
	if entry["server"] != "scanner" || entry["tool"] != "scan_patch" {
		t.Errorf("server/tool mismatch: %v", entry)
	}
	if _, hasCommand := entry["command"]; hasCommand {
		t.Errorf("mcp_tool entry must not carry command: %v", entry)
	}
	input, ok := entry["input"].(map[string]any)
	if !ok || input["patch"] != "${tool_input.command}" {
		t.Errorf("input mismatch: %v", entry["input"])
	}
	if entry["timeout"] != float64(30) {
		t.Errorf("timeout = %v, want 30", entry["timeout"])
	}
	if entry["statusMessage"] != "Scanning edited files" {
		t.Errorf("statusMessage = %v", entry["statusMessage"])
	}
}

// A command hook and an mcp_tool hook sharing an event must not
// collapse into one entry just because both have empty/matching
// identity fields; each keeps its own shape in the output.
func TestEmit_HooksJSON_MCPToolAndCommandHooksCoexist(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "fmt", Meta: map[string]any{
			"event": "PostToolUse", "matcher": "Write", "command": "gofmt -w",
		}},
		{Kind: spec.KindHook, Name: "scan", Meta: map[string]any{
			"event": "PostToolUse", "matcher": "Write", "type": "mcp_tool",
			"server": "scanner", "tool": "scan_patch",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"command": "export AGNOSTIC_AI_TARGET=codex; gofmt -w"`, `"type": "mcp_tool"`, `"server": "scanner"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q in:\n%s", want, raw)
		}
	}
}

// An mcp_tool hook with no server or tool has no identity to key on
// and no command to fall back to, so it is dropped rather than
// emitting a malformed entry.
func TestEmit_HooksJSON_MCPToolMissingServerOrToolIsSkipped(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "bad", Meta: map[string]any{
			"event": "PostToolUse", "type": "mcp_tool", "tool": "scan_patch",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/hooks.json")); !os.IsNotExist(err) {
		t.Errorf("expected no hooks.json for a hook with no usable identity, err=%v", err)
	}
}

// Two grouped matchers that share one command stay whole expressions in
// the union, so the emitted matcher compiles and covers both (#1733).
func TestEmit_HooksJSON_UnionsGroupedMatchersAsWholeExpressions(t *testing.T) {
	dir := testutil.TempCwd(t)
	const first, second = "^(Bash|exec)$", "^(Bash|apply_patch)$"
	hook := func(name, matcher string) spec.Entry {
		return spec.Entry{Kind: spec.KindHook, Name: name, Meta: map[string]any{
			"event": "PreToolUse", "matcher": matcher, "command": "echo go",
		}}
	}
	entries := []spec.Entry{hook("h1", first), hook("h2", second)}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	groups := doc.Hooks["PreToolUse"]
	if len(groups) != 1 {
		t.Fatalf("want one merged group, got:\n%s", raw)
	}
	matcher := groups[0].Matcher
	re, err := regexp.Compile(matcher)
	if err != nil {
		t.Fatalf("emitted matcher %q is not a regexp: %v", matcher, err)
	}
	for _, tool := range []string{"Bash", "exec", "apply_patch"} {
		if !re.MatchString(tool) {
			t.Errorf("matcher %q does not match %s", matcher, tool)
		}
	}
	if re.MatchString("Grep") {
		t.Errorf("matcher %q matches Grep", matcher)
	}
	for _, m := range []string{first, second} {
		if !(Adapter{}).HookMatcherCovers(matcher, m) {
			t.Errorf("emitted %q does not cover %q", matcher, m)
		}
	}
	if (Adapter{}).HookMatcherCovers(matcher, "^(Bash|Read)$") {
		t.Errorf("emitted %q covers a matcher it does not contain", matcher)
	}
	if (Adapter{}).HookMatcherCovers("^(Bash|exec)$|apply_patch)$", second) {
		t.Errorf("a malformed union must not cover %q", second)
	}
}

// Claude Code's matcher rules, which Codex shares, read a list of plain
// names separated by | or , as exact names. Merging such a list with
// another must not turn it into a regex that reads the comma as a literal.
func TestEmit_HooksJSON_UnionKeepsCommaListsExact(t *testing.T) {
	dir := testutil.TempCwd(t)
	hook := func(name, matcher string) spec.Entry {
		return spec.Entry{Kind: spec.KindHook, Name: name, Meta: map[string]any{
			"event": "PreToolUse", "matcher": matcher, "command": "echo go",
		}}
	}
	entries := []spec.Entry{hook("h1", "Bash,apply_patch"), hook("h2", "Edit")}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	groups := doc.Hooks["PreToolUse"]
	if len(groups) != 1 {
		t.Fatalf("want one merged group, got:\n%s", raw)
	}
	matcher := groups[0].Matcher
	if matcher != "Bash|apply_patch|Edit" {
		t.Errorf("matcher = %q, want Bash|apply_patch|Edit", matcher)
	}
	for _, tool := range []string{"Bash", "apply_patch", "Edit"} {
		if ok, err := hookrun.Matches(matcher, tool); err != nil || !ok {
			t.Errorf("hookrun reads %q as not matching %s (err %v)", matcher, tool, err)
		}
	}
	for _, m := range []string{"Bash,apply_patch", "Edit"} {
		if !(Adapter{}).HookMatcherCovers(matcher, m) {
			t.Errorf("emitted %q does not cover %q", matcher, m)
		}
	}
	if !(Adapter{}).HookMatcherCovers("Bash,apply_patch|Edit", "Bash") {
		t.Error("a comma list written natively must cover its names")
	}
}

func emittedMatcher(t *testing.T, matchers ...string) string {
	t.Helper()
	dir := testutil.TempCwd(t)
	var entries []spec.Entry
	for i, m := range matchers {
		entries = append(entries, spec.Entry{Kind: spec.KindHook, Name: "h" + string(rune('a'+i)), Meta: map[string]any{
			"event": "PreToolUse", "matcher": m, "command": "echo go",
		}})
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Hooks["PreToolUse"]) != 1 {
		t.Fatalf("want one merged group, got:\n%s", raw)
	}
	return doc.Hooks["PreToolUse"][0].Matcher
}

// Once a union holds a regex, hookrun reads the whole matcher as a regex,
// so exact names must be anchored or they match as substrings.
func TestEmit_HooksJSON_MixedUnionAnchorsExactNames(t *testing.T) {
	matcher := emittedMatcher(t, "Bash,apply_patch", "^(Edit|Write)$")
	for tool, want := range map[string]bool{
		"Bash": true, "apply_patch": true, "Edit": true, "Write": true,
		"mcp__server__apply_patch": false, "mcp__x__Bash": false,
	} {
		if got, err := hookrun.Matches(matcher, tool); err != nil || got != want {
			t.Errorf("%q matches %s = %v (err %v), want %v", matcher, tool, got, err, want)
		}
	}
	for _, m := range []string{"Bash,apply_patch", "Bash", "^(Edit|Write)$"} {
		if !(Adapter{}).HookMatcherCovers(matcher, m) {
			t.Errorf("emitted %q does not cover %q", matcher, m)
		}
	}
	if (Adapter{}).HookMatcherCovers(matcher, "Read") {
		t.Errorf("emitted %q covers Read", matcher)
	}
}

// A merged matcher fires on exactly the tools one of its specs fires on,
// under hookrun's rule for exact lists and regexes.
func TestEmit_HooksJSON_MixedUnionKeepsEachSpecsMatchSet(t *testing.T) {
	tools := []string{"Bash", "exec", "apply_patch", "Edit", "Write", "Grep", "mcp__fs__read", "mcp__x__Bash", "mcp__server__apply_patch", "mcp__"}
	cases := [][]string{
		{"mcp__*", "^(Bash|exec)$"},
		{"Bash,apply_patch", "^(Edit|Write)$"},
		{"Bash|Edit", "mcp__.*"},
		{"*", "^(Bash|exec)$"},
		{"Bash", "Edit", "^Grep$"},
		{"Bash,Edit", "mcp__fs__.*", "^Write$"},
	}
	for _, specs := range cases {
		t.Run(strings.Join(specs, " + "), func(t *testing.T) {
			matcher := emittedMatcher(t, specs...)
			if _, err := regexp.Compile(matcher); err != nil {
				t.Fatalf("emitted %q: %v", matcher, err)
			}
			for _, tool := range tools {
				want := false
				for _, m := range specs {
					ok, err := hookrun.Matches(m, tool)
					if err != nil {
						t.Fatal(err)
					}
					want = want || ok
				}
				if got, err := hookrun.Matches(matcher, tool); err != nil || got != want {
					t.Errorf("%q matches %s = %v (err %v), want %v", matcher, tool, got, err, want)
				}
			}
			for _, m := range specs {
				if !(Adapter{}).HookMatcherCovers(matcher, m) {
					t.Errorf("emitted %q does not cover %q", matcher, m)
				}
			}
		})
	}
}

// Two commands whose segment lists join to the same string must not share
// a group: Bash + ^apply_patch$ (two specs) and Bash|^apply_patch$ (one
// regex spec) render differently and match differently.
func TestEmit_HooksJSON_SimilarJoinedMatchersStaySeparate(t *testing.T) {
	tools := []string{"Bash", "apply_patch", "mcp__server__Bash", "mcp__server__apply_patch", "Grep"}
	hook := func(name, matcher, command string) spec.Entry {
		return spec.Entry{Kind: spec.KindHook, Name: name, Meta: map[string]any{
			"event": "PreToolUse", "matcher": matcher, "command": command,
		}}
	}
	a1, a2 := hook("a1", "Bash", "echo a"), hook("a2", "^apply_patch$", "echo a")
	b := hook("b", "Bash|^apply_patch$", "echo b")
	for name, entries := range map[string][]spec.Entry{"A first": {a1, a2, b}, "B first": {b, a1, a2}} {
		t.Run(name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Hooks map[string][]struct {
					Matcher string `json:"matcher"`
					Hooks   []struct {
						Command string `json:"command"`
					} `json:"hooks"`
				} `json:"hooks"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			own := map[string][]string{"echo a": {"Bash", "^apply_patch$"}, "echo b": {"Bash|^apply_patch$"}}
			seen := 0
			for _, group := range doc.Hooks["PreToolUse"] {
				for _, h := range group.Hooks {
					seen++
					for _, tool := range tools {
						want := false
						for _, m := range own[h.Command[strings.LastIndex(h.Command, "echo"):]] {
							ok, err := hookrun.Matches(m, tool)
							if err != nil {
								t.Fatal(err)
							}
							want = want || ok
						}
						if got, err := hookrun.Matches(group.Matcher, tool); err != nil || got != want {
							t.Errorf("%s: %q matches %s = %v (err %v), want %v", h.Command, group.Matcher, tool, got, err, want)
						}
					}
				}
			}
			if seen != 2 {
				t.Errorf("want 2 commands emitted, got %d:\n%s", seen, raw)
			}
		})
	}
}

// A literal parenthesis or pipe inside an escape or a character class is
// not a group boundary, so the merged matcher still covers its sources.
func TestEmit_HooksJSON_UnionCoversRegexesWithLiteralParens(t *testing.T) {
	for _, regex := range []string{`[^)]*Bash`, `[)]x`, `\)x`, `[]|)]x`, `[^]|)]x`, `(a\))b`, `[[:alpha:])]x`, `x[(]`} {
		t.Run(regex, func(t *testing.T) {
			matcher := emittedMatcher(t, regex, "apply_patch")
			if _, err := regexp.Compile(matcher); err != nil {
				t.Fatalf("emitted %q: %v", matcher, err)
			}
			for _, m := range []string{regex, "apply_patch"} {
				if !(Adapter{}).HookMatcherCovers(matcher, m) {
					t.Errorf("emitted %q does not cover %q", matcher, m)
				}
			}
			if (Adapter{}).HookMatcherCovers(matcher, "Read") {
				t.Errorf("emitted %q covers Read", matcher)
			}
		})
	}
}

func TestEmit_HooksJSON_SingleSpecMatcherUnchanged(t *testing.T) {
	for _, m := range []string{"^(Bash|exec)$", "Bash|apply_patch", "mcp__fs__.*"} {
		if got := emittedMatcher(t, m); got != m {
			t.Errorf("single spec %q emitted as %q", m, got)
		}
	}
}

func emitCodexHooks(t *testing.T, entries []spec.Entry) map[string][]map[string]any {
	t.Helper()
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".codex", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse hooks.json: %v\n%s", err, data)
	}
	return doc.Hooks
}

// A spec with no matcher runs on every tool. Sharing its command with a
// spec that names one tool must not narrow it to that tool.
func TestEmit_HooksJSON_AnEveryToolHookStaysUnrestricted(t *testing.T) {
	for _, order := range [][]string{{"", "Bash"}, {"Bash", ""}} {
		entries := []spec.Entry{}
		for i, matcher := range order {
			meta := map[string]any{"event": "PreToolUse", "command": "./audit.sh"}
			if matcher != "" {
				meta["matcher"] = matcher
			}
			entries = append(entries, spec.Entry{Kind: spec.KindHook, Name: string(rune('a' + i)), Meta: meta})
		}
		groups := emitCodexHooks(t, entries)["PreToolUse"]
		if len(groups) != 1 {
			t.Fatalf("order %q: want one group, got %v", order, groups)
		}
		if matcher, ok := groups[0]["matcher"]; ok {
			t.Errorf("order %q: the hook must keep running on every tool, got matcher %v", order, matcher)
		}
	}
}

// A blocking guard that shares its command with an async logging hook
// must stay blocking.
func TestEmit_HooksJSON_AnAsyncSpecLeavesABlockingOneBlocking(t *testing.T) {
	groups := emitCodexHooks(t, []spec.Entry{
		{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Bash", "command": "./check.sh",
		}},
		{Kind: spec.KindHook, Name: "log", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Edit|Write", "command": "./check.sh", "async": true,
		}},
	})["PreToolUse"]
	async := map[string]bool{}
	for _, group := range groups {
		matcher, _ := group["matcher"].(string)
		for _, hook := range group["hooks"].([]any) {
			async[matcher], _ = hook.(map[string]any)["async"].(bool)
		}
	}
	if len(async) != 2 || async["Bash"] || !async["Edit|Write"] {
		t.Errorf("want a blocking Bash handler and an async Edit|Write one, got %v", groups)
	}
}

// Codex 0.173.0 lets a synchronous command or MCP tool hook set
// `onFailure: "block"` (HookHandlerConfig.onFailure, HookFailurePolicy
// continue|block), so a portable `failClosed: true` writes it (#4671).
func TestEmit_HooksJSON_FailClosedWritesOnFailureBlock(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Bash", "command": "./guard.sh", "failClosed": true,
		}},
		{Kind: spec.KindHook, Name: "scan", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Write", "type": "mcp_tool", "server": "scanner", "tool": "scan", "failClosed": true,
		}},
		{Kind: spec.KindHook, Name: "log", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Edit", "command": "./log.sh",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".codex/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Matcher string           `json:"matcher"`
			Hooks   []map[string]any `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, group := range doc.Hooks["PreToolUse"] {
		got[group.Matcher] = group.Hooks[0]["onFailure"]
	}
	if got["Bash"] != "block" || got["Write"] != "block" || got["Edit"] != nil {
		t.Errorf("onFailure by matcher = %v\n%s", got, raw)
	}
}

// A blocking guard and a non-blocking hook that share an event and command
// stay two handlers, so the guard keeps its policy.
func TestEmit_HooksJSON_FailClosedKeepsGuardApartFromSameCommand(t *testing.T) {
	testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "a", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "./c.sh"}},
		{Kind: spec.KindHook, Name: "b", Meta: map[string]any{"event": "PreToolUse", "matcher": "Bash", "command": "./c.sh", "failClosed": true}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(".codex/hooks.json")
	if strings.Count(string(raw), `"command": `) != 2 || strings.Count(string(raw), `"onFailure": "block"`) != 1 {
		t.Errorf("want one blocking and one plain handler:\n%s", raw)
	}
}

// Codex limits onFailure to synchronous hooks, so an async hook leaves it
// out and says so.
func TestEmit_HooksJSON_FailClosedOnAsyncHookIsNoted(t *testing.T) {
	testutil.TempCwd(t)
	collector, buf := captureNotes()
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "bg", Meta: map[string]any{"event": "PreToolUse", "command": "./bg.sh", "async": true, "failClosed": true}},
	}
	if err := New().Emit(emit.NewSession(collector), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	collector.FlushCoverageNotes()
	raw, _ := os.ReadFile(".codex/hooks.json")
	if strings.Contains(string(raw), "onFailure") {
		t.Errorf("async hook must not carry onFailure:\n%s", raw)
	}
	if !strings.Contains(buf.String(), "failClosed") {
		t.Errorf("want a failClosed note, got %q", buf.String())
	}
}

// Codex skips a hook with onFailure block on these events, so the key stays
// out and a note says why.
func TestEmit_HooksJSON_FailClosedLeftOutWhereCodexSkipsTheHook(t *testing.T) {
	for _, event := range []string{"SessionEnd", "PreModelRequest", "PostModelRequest"} {
		testutil.TempCwd(t)
		collector, buf := captureNotes()
		entries := []spec.Entry{
			{Kind: spec.KindHook, Name: "g", Meta: map[string]any{"event": event, "command": "./g.sh", "failClosed": true}},
			{Kind: spec.KindHook, Name: "m", Meta: map[string]any{"event": event, "type": "mcp_tool", "server": "s", "tool": "t", "failClosed": true}},
		}
		if err := New().Emit(emit.NewSession(collector), spec.NewBundle(entries), &config.Config{}, false); err != nil {
			t.Fatal(err)
		}
		collector.FlushCoverageNotes()
		raw, _ := os.ReadFile(".codex/hooks.json")
		if !strings.Contains(string(raw), event) || strings.Contains(string(raw), "onFailure") {
			t.Errorf("%s: want the hook without onFailure:\n%s", event, raw)
		}
		if !strings.Contains(buf.String(), "failClosed") {
			t.Errorf("%s: want a failClosed note, got %q", event, buf.String())
		}
	}
}

// Codex skips MCP tool hooks on SessionEnd when it loads hooks.json.
func TestEmit_HooksJSON_LeavesOutSessionEndMCPToolHook(t *testing.T) {
	dir := testutil.TempCwd(t)
	mcp := func(name, event, tool string) spec.Entry {
		return spec.Entry{Kind: spec.KindHook, Name: name, Meta: map[string]any{"event": event, "type": "mcp_tool", "server": "s", "tool": tool}}
	}
	entries := []spec.Entry{
		mcp("end", "SessionEnd", "on_end"),
		mcp("stop", "Stop", "on_stop"),
		{Kind: spec.KindHook, Name: "log", Meta: map[string]any{"event": "SessionEnd", "command": "./log.sh"}},
	}
	notes, out := captureNotes()
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".codex", "hooks.json"))
	if strings.Contains(got, "on_end") {
		t.Errorf("SessionEnd MCP tool hook was written:\n%s", got)
	}
	for _, want := range []string{`"SessionEnd"`, "./log.sh", "on_stop"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(out.String(), "does not run MCP tool hooks on SessionEnd") {
		t.Errorf("no note for the hook left out:\n%s", out.String())
	}
	if !notes.OmittedEntry(target, spec.KindHook, "end") || notes.OmittedEntry(target, spec.KindHook, "stop") {
		t.Error("only the hook left out must be recorded as omitted")
	}
}
