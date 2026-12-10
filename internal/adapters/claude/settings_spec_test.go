package claude

import (
	"encoding/json"
	"io"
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

func settingsEntry(meta map[string]any) spec.Entry {
	return spec.Entry{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: meta}
}

func TestBuildSpecSettings_MapsPermissionsAndModel(t *testing.T) {
	got := buildSpecSettings([]spec.Entry{settingsEntry(map[string]any{
		"model":       "claude-opus-4-8",
		"permissions": map[string]any{"allow": []any{"Bash(go test:*)"}, "deny": []any{"Bash(rm:*)"}},
	})}, emit.DiscardNotes)

	if got["model"] != "claude-opus-4-8" {
		t.Errorf("model = %v, want claude-opus-4-8", got["model"])
	}
	perms, ok := got["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("permissions missing or wrong type: %v", got["permissions"])
	}
	if allow, _ := perms["allow"].([]any); len(allow) != 1 || allow[0] != "Bash(go test:*)" {
		t.Errorf("allow = %v", perms["allow"])
	}
	if _, hasAsk := perms["ask"]; hasAsk {
		t.Errorf("ask must be omitted when empty, got %v", perms["ask"])
	}
}

func TestBuildSpecSettings_MergesMultipleSpecsDeduped(t *testing.T) {
	got := buildSpecSettings([]spec.Entry{
		settingsEntry(map[string]any{"permissions": map[string]any{"allow": []any{"A", "B"}}}),
		settingsEntry(map[string]any{"permissions": map[string]any{"allow": []any{"B", "C"}}, "model": "m"}),
	}, emit.DiscardNotes)
	allow, _ := got["permissions"].(map[string]any)["allow"].([]any)
	if len(allow) != 3 {
		t.Fatalf("expected deduped allow of 3, got %v", allow)
	}
	want := []any{"A", "B", "C"}
	for i := range want {
		if allow[i] != want[i] {
			t.Errorf("allow[%d] = %v, want %v", i, allow[i], want[i])
		}
	}
	if got["model"] != "m" {
		t.Errorf("model = %v, want m", got["model"])
	}
}

func TestBuildSpecSettings_EmptyWhenNoFields(t *testing.T) {
	if got := buildSpecSettings(nil, emit.DiscardNotes); len(got) != 0 {
		t.Errorf("expected empty map, got %v", got)
	}
	if got := buildSpecSettings([]spec.Entry{settingsEntry(map[string]any{"unrelated": "x"})}, emit.DiscardNotes); len(got) != 0 {
		t.Errorf("expected empty map for unmapped fields, got %v", got)
	}
}

func TestBuildSpecSettings_ProtectedPathsBecomeEditRules(t *testing.T) {
	got := buildSpecSettings([]spec.Entry{
		settingsEntry(map[string]any{"permissions": map[string]any{"ask": []any{"Bash(git push:*)"}}}),
		settingsEntry(map[string]any{"protected": map[string]any{"paths": []any{".github/**", "composer.lock"}, "reason": "CI"}}),
		settingsEntry(map[string]any{"protected": map[string]any{"paths": []any{"migrations/"}, "decision": "deny"}}),
	}, emit.DiscardNotes)
	perms := got["permissions"].(map[string]any)
	if want := []any{"Bash(git push:*)", "Edit(/.github/**)", "Edit(/composer.lock)"}; !reflect.DeepEqual(perms["ask"], want) {
		t.Errorf("ask = %v, want %v", perms["ask"], want)
	}
	if want := []any{"Edit(/migrations/**)"}; !reflect.DeepEqual(perms["deny"], want) {
		t.Errorf("deny = %v, want %v", perms["deny"], want)
	}
}

func TestEmit_RejectsAnInvalidProtectedBlock(t *testing.T) {
	testutil.TempCwd(t)
	b := spec.NewBundle([]spec.Entry{settingsEntry(map[string]any{"protected": map[string]any{"paths": []any{"../x"}}})})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, &config.Config{}, false); err == nil {
		t.Fatal("want an error for a path outside the project")
	}
}

// A settings spec alone (no hooks, no config) still writes settings.json.
func TestEmit_SettingsSpecWritesSettingsJSON(t *testing.T) {
	dir := testutil.TempCwd(t)
	b := spec.NewBundle([]spec.Entry{settingsEntry(map[string]any{
		"model":       "claude-opus-4-8",
		"permissions": map[string]any{"deny": []any{"Bash(rm:*)"}},
	})})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read settings.json: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse settings.json: %v", err)
	}
	if doc["model"] != "claude-opus-4-8" {
		t.Errorf("model = %v", doc["model"])
	}
	if _, ok := doc["permissions"]; !ok {
		t.Errorf("permissions missing: %s", raw)
	}
}

// Claude-specific config (`outputs.claude.settings`) overrides the generic
// settings spec for scalars like model, since it is the more specific source.
func TestEmit_ConfigSettingsOverrideSpec(t *testing.T) {
	dir := testutil.TempCwd(t)
	b := spec.NewBundle([]spec.Entry{settingsEntry(map[string]any{"model": "spec-model"})})
	cfg := &config.Config{Outputs: map[string]config.Output{
		"claude": {Settings: &config.ClaudeSettings{Model: "config-model"}},
	}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, cfg, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	if got := readSettings(t, dir)["model"]; got != "config-model" {
		t.Errorf("config must win: model = %v, want config-model", got)
	}
}

// permissions are additive across layers: spec allow + config deny must both
// survive, not clobber each other (a wholesale key replace would drop one).
func TestEmit_SpecAndConfigPermissionsUnion(t *testing.T) {
	dir := testutil.TempCwd(t)
	b := spec.NewBundle([]spec.Entry{settingsEntry(map[string]any{
		"permissions": map[string]any{"allow": []any{"Bash(go test:*)"}},
	})})
	cfg := &config.Config{Outputs: map[string]config.Output{
		"claude": {Settings: &config.ClaudeSettings{Permissions: &config.ClaudePermissions{Deny: []string{"Bash(rm:*)"}}}},
	}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, cfg, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	perms := readSettings(t, dir)["permissions"].(map[string]any)
	if allow, _ := perms["allow"].([]any); len(allow) != 1 || allow[0] != "Bash(go test:*)" {
		t.Errorf("spec allow lost: %v", perms["allow"])
	}
	if deny, _ := perms["deny"].([]any); len(deny) != 1 || deny[0] != "Bash(rm:*)" {
		t.Errorf("config deny lost: %v", perms["deny"])
	}
}

// An imported overlay permissions block (the base layer) must survive a
// settings spec touching only a different sub-list (#432 review): the spec's
// deny must not erase the overlay's allow.
func TestEmit_OverlayPermissionsSurviveSpec(t *testing.T) {
	dir := testutil.TempCwd(t)
	// Overlay carries a list rule AND a sibling key the adapter does not
	// model (defaultMode). Both must survive a spec that touches only deny.
	overlay := `{"permissions":{"defaultMode":"acceptEdits","allow":["Bash(overlay:*)"]}}`
	overlayPath := filepath.Join(dir, ".agnostic-ai", "overlays", "claude.settings.json")
	if err := os.MkdirAll(filepath.Dir(overlayPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayPath, []byte(overlay), 0o644); err != nil {
		t.Fatal(err)
	}
	b := spec.NewBundle([]spec.Entry{settingsEntry(map[string]any{
		"permissions": map[string]any{"deny": []any{"Bash(rm:*)"}},
	})})
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), b, &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	perms := readSettings(t, dir)["permissions"].(map[string]any)
	if allow, _ := perms["allow"].([]any); len(allow) != 1 || allow[0] != "Bash(overlay:*)" {
		t.Errorf("overlay allow lost: %v", perms["allow"])
	}
	if deny, _ := perms["deny"].([]any); len(deny) != 1 || deny[0] != "Bash(rm:*)" {
		t.Errorf("spec deny missing: %v", perms["deny"])
	}
	if perms["defaultMode"] != "acceptEdits" {
		t.Errorf("overlay sibling key defaultMode dropped: %v", perms["defaultMode"])
	}
}

func readSettings(t *testing.T, dir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read settings.json: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse settings.json: %v", err)
	}
	return doc
}

// An `x-claude` key on a settings spec reaches `.claude/settings.json`
// untouched, and leaves the managed `model` and `permissions` alone.
// Claude Code's settings file carries keys this project does not
// model, `cleanupPeriodDays` among them, and the hatch is how an
// author reaches them from a spec (#949).
func TestEmit_SettingsCustomTargetKeysReachTheFile(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{settingsEntry(map[string]any{
		"model":       "claude-opus-4-8",
		"permissions": map[string]any{"allow": []any{"Bash(go test:*)"}},
		"x-claude":    map[string]any{"cleanupPeriodDays": 30},
	})}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if days, _ := got["cleanupPeriodDays"].(float64); days != 30 {
		t.Errorf("x-claude.cleanupPeriodDays never reached the file: %s", raw)
	}
	if got["model"] != "claude-opus-4-8" {
		t.Errorf("model = %#v, want the managed key untouched", got["model"])
	}
	perms, _ := got["permissions"].(map[string]any)
	if allow, _ := perms["allow"].([]any); len(allow) != 1 {
		t.Errorf("permissions = %#v, want the managed key untouched", got["permissions"])
	}
	if _, hasX := got["x-claude"]; hasX {
		t.Errorf("the x-claude wrapper must not be written: %s", raw)
	}
}

func TestEmit_RejectsAnInvalidCustomEnv(t *testing.T) {
	dir := testutil.TempCwd(t)
	entry := settingsEntry(map[string]any{"x-claude": map[string]any{"env": "BUILD=1"}})
	blankEnv := settingsEntry(map[string]any{"x-claude": map[string]any{"env": nil}})
	b := spec.NewBundle([]spec.Entry{entry, blankEnv})
	cfg := &config.Config{Outputs: map[string]config.Output{
		"claude": {Settings: &config.ClaudeSettings{Env: map[string]string{"BUILD": "base"}}},
	}}

	err := New().Emit(emit.NewSession(emit.DiscardNotes), b, cfg, false)
	if want := entry.Path + ": x-claude.env must be a mapping"; err == nil || err.Error() != want {
		t.Errorf("emit error = %v, want %q", err, want)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude")); !os.IsNotExist(err) {
		t.Errorf("emit created .claude (stat: %v)", err)
	}
}

func TestEmit_SettingsCustomShapeConflictNotesOnTheSession(t *testing.T) {
	cases := []struct {
		name string
		key  string
		meta map[string]any
		cfg  *config.Config
	}{
		{
			name: "permissions as a string",
			key:  "permissions",
			meta: map[string]any{
				"permissions": map[string]any{"deny": []any{"Bash(rm -rf /)"}},
				"x-claude":    map[string]any{"permissions": "oops"},
			},
			cfg: &config.Config{},
		},
		{
			name: "permissions as a list",
			key:  "permissions",
			meta: map[string]any{
				"permissions": map[string]any{"deny": []any{"Bash(rm -rf /)"}},
				"x-claude":    map[string]any{"permissions": []any{"bash"}},
			},
			cfg: &config.Config{},
		},
		{
			name: "model as an object",
			key:  "model",
			meta: map[string]any{
				"model":    "claude-opus-4-8",
				"x-claude": map[string]any{"model": map[string]any{"name": "claude-opus-4-8"}},
			},
			cfg: &config.Config{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			emit.DefaultNotes().ResetCoverageNotes()
			notes, buf := adaptertest.NewNotes()
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{settingsEntry(tc.meta)}), tc.cfg, false); err != nil {
				t.Fatal(err)
			}
			if shared := emit.DefaultNotes().PendingCoverageNotesCount(); shared != 0 {
				t.Errorf("emit recorded %d coverage notes on the shared collector", shared)
			}
			notes.FlushCoverageNotes()
			want := "`translated " + tc.key + "` on 1 settings has no effect on claude (x-claude." + tc.key + " holds a different shape, so the hatch value replaces it instead of merging with it)"
			if got := strings.Count(buf.String(), want); got != 1 {
				t.Errorf("note printed %d times, want once:\n%s", got, buf.String())
			}
		})
	}
}

func TestEmit_SettingsCustomShapeNoteSkipsValuesNoTranslationWrote(t *testing.T) {
	statusLine := map[string]any{"type": "command", "command": "echo status"}
	cases := []struct {
		name    string
		file    string
		content string
		meta    map[string]any
		cfg     *config.Config
	}{
		{
			name:    "config object over an overlay string",
			file:    ".agnostic-ai/overlays/claude.settings.json",
			content: `{"statusLine": "x"}`,
			cfg: &config.Config{Outputs: map[string]config.Output{
				"claude": {Settings: &config.ClaudeSettings{StatusLine: &config.ClaudeStatusLine{Type: "command", Command: "echo status"}}},
			}},
		},
		{
			name:    "hatch object over a hand-written string",
			file:    ".claude/settings.json",
			content: `{"statusLine": "mine"}`,
			meta:    map[string]any{"x-claude": map[string]any{"statusLine": statusLine}},
			cfg:     &config.Config{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			if err := os.MkdirAll(filepath.Dir(tc.file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(tc.file, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			var entries []spec.Entry
			if tc.meta != nil {
				entries = []spec.Entry{settingsEntry(tc.meta)}
			}
			notes, buf := adaptertest.NewNotes()
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), tc.cfg, false); err != nil {
				t.Fatal(err)
			}
			notes.FlushCoverageNotes()
			if strings.Contains(buf.String(), "holds a different shape") {
				t.Errorf("no translated value was replaced, yet a note printed:\n%s", buf.String())
			}
			raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got["statusLine"], statusLine) {
				t.Errorf("statusLine = %#v, want the object %#v", got["statusLine"], statusLine)
			}
		})
	}
}

func TestEmit_SettingsCustomDenyListMergesWithoutANote(t *testing.T) {
	dir := testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	entries := []spec.Entry{settingsEntry(map[string]any{
		"permissions": map[string]any{"deny": []any{"Bash(rm -rf /)"}},
		"x-claude":    map[string]any{"permissions": map[string]any{"deny": []any{"Bash(curl:*)"}}},
	})}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "translated permissions") {
		t.Errorf("same-shaped hatch raised a conflict note:\n%s", buf.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Bash(rm -rf /)", "Bash(curl:*)"}; !reflect.DeepEqual(got.Permissions.Deny, want) {
		t.Errorf("deny = %v, want both lists merged %v", got.Permissions.Deny, want)
	}
}

// A settings spec carrying only an `x-claude` key still writes the
// file, the same as one carrying only a portable model (#949).
func TestEmit_SettingsCustomTargetKeysAloneWriteTheFile(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{settingsEntry(map[string]any{
		"x-claude": map[string]any{"cleanupPeriodDays": 30},
	})}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("hatch-only settings spec wrote no file: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if days, _ := got["cleanupPeriodDays"].(float64); days != 30 {
		t.Errorf("x-claude.cleanupPeriodDays never reached the file: %s", raw)
	}
}

// An `x-claude.permissions.deny` rule joins the translated deny list
// rather than replacing the whole block. The author wrote one more
// rule, not a smaller policy, and a deny rule that leaves the file
// without a word is the failure this guards (#966).
func TestEmit_SettingsCustomPermissionsJoinTheTranslatedOnes(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{settingsEntry(map[string]any{
		"permissions": map[string]any{
			"deny":  []any{"Bash(rm:*)", "Read(secret/**)"},
			"allow": []any{"Bash(go test:*)"},
		},
		"x-claude": map[string]any{
			"permissions": map[string]any{
				"deny":        []any{"AuthorOnly"},
				"defaultMode": "plan",
			},
		},
	})}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	perms, _ := got["permissions"].(map[string]any)
	wantDeny := []any{"Bash(rm:*)", "Read(secret/**)", "AuthorOnly"}
	if !reflect.DeepEqual(perms["deny"], wantDeny) {
		t.Errorf("deny = %#v, want %#v", perms["deny"], wantDeny)
	}
	if allow, _ := perms["allow"].([]any); len(allow) != 1 {
		t.Errorf("allow = %#v, want the translated allow list kept", perms["allow"])
	}
	if perms["defaultMode"] != "plan" {
		t.Errorf("defaultMode = %#v, want the hatch sibling key kept", perms["defaultMode"])
	}
}

func TestBuildSpecSettings_MapsEffortToEffortLevel(t *testing.T) {
	got := buildSpecSettings([]spec.Entry{settingsEntry(map[string]any{"effort": map[string]any{"claude": "xhigh", "default": "high"}})}, emit.DiscardNotes)
	if got["effortLevel"] != "xhigh" {
		t.Errorf("effortLevel = %v, want xhigh", got["effortLevel"])
	}
	if got := buildSpecSettings([]spec.Entry{settingsEntry(map[string]any{"effort": "max"})}, emit.DiscardNotes); got["effortLevel"] != nil {
		t.Errorf("max is not a project effortLevel, got %v", got["effortLevel"])
	}
}

func TestBuildSpecSettings_ModelMapForOtherTargetOnly(t *testing.T) {
	got := buildSpecSettings([]spec.Entry{settingsEntry(map[string]any{
		"model": map[string]any{"codex": "gpt-6-luna"},
	})}, emit.DiscardNotes)
	if _, ok := got["model"]; ok {
		t.Errorf("a codex-only model must not reach Claude: %v", got)
	}
	got = buildSpecSettings([]spec.Entry{settingsEntry(map[string]any{
		"model": map[string]any{"codex": "gpt-6-luna", "default": "opus"},
	})}, emit.DiscardNotes)
	if got["model"] != "opus" {
		t.Errorf("model = %v, want the default opus", got["model"])
	}
}
