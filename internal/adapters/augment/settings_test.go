package augment

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func settingsDoc(t *testing.T, dir string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, defaultSettingsFile))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("parse settings: %v", err)
	}
	return got
}

// Every rule is an object whose `permission` is an object with a
// `type` field. The vendor is explicit that the bare-string form is
// malformed and dropped, so a regression here silently discards the
// whole policy (docs.augmentcode.com/cli/permissions).
func TestEmit_SettingsWritesObjectPermissions(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Read", "Bash(npm test:*)"},
			"deny":  []any{"Bash(rm -rf)", "Write"},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	want := []any{
		map[string]any{"toolName": "terminal", "shellInputRegex": `^rm -rf$`, "permission": map[string]any{"type": "deny"}},
		map[string]any{"toolName": "write", "permission": map[string]any{"type": "deny"}},
		map[string]any{"toolName": "read", "permission": map[string]any{"type": "allow"}},
		map[string]any{"toolName": "terminal", "shellInputRegex": `^npm test`, "permission": map[string]any{"type": "allow"}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Errorf("toolPermissions =\n%#v\nwant\n%#v", rules, want)
	}
}

// Augment evaluates top-down, first match wins, so deny rules have to
// precede allow rules or a broad allow shadows a narrow deny.
func TestEmit_SettingsOrdersDenyBeforeAllow(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Bash"},
			"deny":  []any{"Bash(sudo:*)"},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	first, _ := rules[0].(map[string]any)
	permission, _ := first["permission"].(map[string]any)
	if permission["type"] != "deny" || first["shellInputRegex"] != `^sudo` {
		t.Errorf("deny rule must come first, got: %#v", rules)
	}
}

// Auggie asks before an `ask-user` tool call and denies it with no
// interactive UI. Rules run first match wins, so ask rules sit between
// deny and allow: a deny still wins, and an ask beats a broad allow.
func TestEmit_SettingsAskWritesAskUserBetweenDenyAndAllow(t *testing.T) {
	dir := testutil.TempCwd(t)
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Bash"},
			"ask":   []any{"Bash(git push:*)", "WebFetch"},
			"deny":  []any{"Bash(rm -rf:*)"},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	want := []any{
		map[string]any{"toolName": "terminal", "shellInputRegex": `^rm -rf`, "permission": map[string]any{"type": "deny"}},
		map[string]any{"toolName": "terminal", "shellInputRegex": `^git push`, "permission": map[string]any{"type": "ask-user"}},
		map[string]any{"toolName": "web-fetch", "permission": map[string]any{"type": "ask-user"}},
		map[string]any{"toolName": "terminal", "permission": map[string]any{"type": "allow"}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Errorf("toolPermissions =\n%#v\nwant\n%#v", rules, want)
	}
	if n := emit.PendingCoverageNotesCount(); n != 0 {
		t.Errorf("expected no coverage note, got %d", n)
	}
}

// A path-scoped rule has no Augment form: `read`, `edit`, and `write`
// take no path matcher, so flattening one onto the bare tool would
// broaden it into every file. It drops with a note instead, from the
// ask list as from the others.
func TestEmit_SettingsUnmappableRulesSurfaceCoverageNotes(t *testing.T) {
	dir := testutil.TempCwd(t)
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })

	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Read(src/**)", "Read"},
			"ask":   []any{"Edit(secrets/**)"},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()
	note := buf.String()
	for _, want := range []string{"`permissions`", "augment", "x-augment"} {
		if !strings.Contains(note, want) {
			t.Errorf("expected coverage note to mention %q, got: %s", want, note)
		}
	}
	if strings.Contains(note, "permissions.ask") {
		t.Errorf("the ask list has a native type now, got: %s", note)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	if len(rules) != 1 {
		t.Fatalf("only the bare Read rule should survive, got: %#v", rules)
	}
}

// MCP rules translate onto the documented `{tool-name}_{server-name}`
// name. A wildcard has no such name and drops.
func TestEmit_SettingsTranslatesMCPRuleNames(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"deny": []any{"mcp__github__delete_repo", "mcp__github__*"},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	want := []any{
		map[string]any{"toolName": "delete_repo_github", "permission": map[string]any{"type": "deny"}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Errorf("toolPermissions = %#v", rules)
	}
}

// x-augment.toolPermissions passes through verbatim, ahead of the
// translated rules so an explicit native rule is never shadowed.
func TestEmit_SettingsPassesThroughXAugmentRules(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{
			"permissions": map[string]any{"allow": []any{"Read"}},
			"x-augment": map[string]any{"toolPermissions": []any{
				map[string]any{"toolName": "terminal", "permission": map[string]any{
					"type": "script-policy", "script": "/opt/validate.sh",
				}},
			}},
		}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	first, _ := rules[0].(map[string]any)
	permission, _ := first["permission"].(map[string]any)
	if permission["type"] != "script-policy" {
		t.Errorf("x-augment rule must come first, got: %#v", rules)
	}
	if len(rules) != 2 {
		t.Errorf("translated rules should still follow, got: %#v", rules)
	}
}

// `mcpServers`, `hooks`, and `toolPermissions` all merge in one write,
// and every other key in the file survives untouched.
func TestEmit_SettingsPreservesForeignKeys(t *testing.T) {
	dir := testutil.TempCwd(t)
	path := filepath.Join(dir, defaultSettingsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"theme":"dark","startupScript":"./boot.sh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"deny": []any{"Bash"},
		}}},
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := settingsDoc(t, dir)
	if got["theme"] != "dark" || got["startupScript"] != "./boot.sh" {
		t.Errorf("foreign keys were not preserved: %#v", got)
	}
	if _, ok := got["mcpServers"]; !ok {
		t.Errorf("mcpServers should merge in the same write: %#v", got)
	}
	if _, ok := got["toolPermissions"]; !ok {
		t.Errorf("toolPermissions missing: %#v", got)
	}
}

// Multiple settings specs layer in source order and a repeated rule
// emits once, so a base and a project spec do not stack duplicates.
func TestEmit_SettingsLayersInSourceOrder(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Read"},
		}}},
		{Kind: spec.KindSettings, Name: "project", Meta: map[string]any{"permissions": map[string]any{
			"allow": []any{"Read", "Edit"},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	rules, _ := settingsDoc(t, dir)["toolPermissions"].([]any)
	want := []any{
		map[string]any{"toolName": "read", "permission": map[string]any{"type": "allow"}},
		map[string]any{"toolName": "edit", "permission": map[string]any{"type": "allow"}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Errorf("toolPermissions = %#v", rules)
	}
}

// Auggie 1.x reads `defaultModel` and `defaultThinkingLevel` from this
// file; 0.x drops the unknown keys and still loads the rest.
func TestEmit_SettingsModelAndEffortWriteDefaults(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"model": "sonnet-4", "effort": "high"}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := settingsDoc(t, dir)
	if got["defaultModel"] != "sonnet-4" || got["defaultThinkingLevel"] != "high" {
		t.Errorf("settings = %#v, want defaultModel and defaultThinkingLevel", got)
	}
	if _, wrote := got["model"]; wrote {
		t.Errorf("settings = %#v, want no `model` key", got)
	}
}

// An effort Auggie does not list stays out of the file with a note.
func TestEmit_SettingsRejectedEffortSurfacesCoverageNote(t *testing.T) {
	dir := testutil.TempCwd(t)
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })

	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"effort": "max"}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()
	if note := buf.String(); !strings.Contains(note, "`effort`") || !strings.Contains(note, "xhigh") {
		t.Errorf("expected an effort coverage note naming the accepted levels, got: %s", note)
	}
	if _, err := os.Stat(filepath.Join(dir, defaultSettingsFile)); !os.IsNotExist(err) {
		t.Errorf("a rejected effort must write no settings file, got err=%v", err)
	}
}

// `x-augment.defaultModel` overrides the portable model.
func TestEmit_SettingsCustomDefaultModelWins(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{
		"model":     "sonnet-4",
		"x-augment": map[string]any{"defaultModel": "opus-4"},
	}}}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if got := settingsDoc(t, dir)["defaultModel"]; got != "opus-4" {
		t.Errorf("defaultModel = %#v, want the x-augment value", got)
	}
}

// An `x-augment` key on a settings spec reaches
// `.augment/settings.json` untouched, and leaves the managed
// `toolPermissions` alone (#949).
func TestEmit_SettingsCustomTargetKeysReachTheFile(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{
		"permissions": map[string]any{"allow": []any{"Bash(go test:*)"}},
		"x-augment":   map[string]any{"shell": "/bin/zsh"},
	}}}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := settingsDoc(t, dir)
	if got["shell"] != "/bin/zsh" {
		t.Errorf("x-augment.shell never reached the file: %#v", got)
	}
	if rules, _ := got["toolPermissions"].([]any); len(rules) != 1 {
		t.Errorf("toolPermissions = %#v, want the managed key untouched", got["toolPermissions"])
	}
	if _, hasX := got["x-augment"]; hasX {
		t.Errorf("the x-augment wrapper must not be written: %#v", got)
	}
}

// The general hatch does not disturb the hand-wired
// `x-augment.toolPermissions` one: a native rule still leads the
// array, ahead of every translated rule, rather than replacing
// them (#949).
func TestEmit_SettingsCustomToolPermissionsStillLeadTheArray(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{{Kind: spec.KindSettings, Name: "defaults", Meta: map[string]any{
		"permissions": map[string]any{"allow": []any{"Bash(go test:*)"}},
		"x-augment": map[string]any{"toolPermissions": []any{
			map[string]any{"toolName": "terminal", "permission": map[string]any{"type": "deny"}},
		}},
	}}}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := settingsDoc(t, dir)
	rules, _ := got["toolPermissions"].([]any)
	if len(rules) != 2 {
		t.Fatalf("toolPermissions = %#v, want the native rule plus the translated one", got["toolPermissions"])
	}
	first, _ := rules[0].(map[string]any)
	permission, _ := first["permission"].(map[string]any)
	if permission["type"] != "deny" {
		t.Errorf("native rule no longer leads the array: %#v", rules)
	}
}

// Same record boundary as qoder (#974): the hatch's server replaces
// the spec's rather than merging into it, so `args` never carries the
// previous binary's flags into the new one.
func TestEmit_SettingsCustomMCPServerReplacesTheWholeRecord(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "foo", Meta: map[string]any{"command": "old-binary", "args": []any{"--from-spec"}}},
		{Kind: spec.KindMCP, Name: "keepme", Meta: map[string]any{"command": "spec-only"}},
		{Kind: spec.KindSettings, Name: "base", Meta: map[string]any{"x-augment": map[string]any{
			"mcpServers": map[string]any{
				"foo": map[string]any{"command": "new-binary", "args": []any{"--from-hatch"}},
			},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, ".augment/settings.json"))), &got); err != nil {
		t.Fatal(err)
	}
	servers, ok := got["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers = %#v, want a map", got["mcpServers"])
	}
	foo, ok := servers["foo"].(map[string]any)
	if !ok {
		t.Fatalf("foo = %#v, want a map", servers["foo"])
	}
	if foo["command"] != "new-binary" {
		t.Errorf("command = %#v, want the hatch's", foo["command"])
	}
	args, _ := foo["args"].([]any)
	if len(args) != 1 || args[0] != "--from-hatch" {
		t.Errorf("args = %#v, want only the hatch's; the spec's must not ride along", foo["args"])
	}
	if _, held := servers["keepme"]; !held {
		t.Errorf("a spec-only server must survive the union: %#v", servers)
	}
}
