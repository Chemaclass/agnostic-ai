package opencode

import (
	"encoding/json"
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

// projectConfig reads the emitted opencode.json back from disk.
func projectConfig(t *testing.T, dir string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, "opencode.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// asJSON reads a permission map back as it lands in opencode.json, so an
// ordered tool object compares equal to a plain map.
func asJSON(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func settingsEntry(name string, lists map[string]any) spec.Entry {
	return spec.Entry{Kind: spec.KindSettings, Name: name, Meta: map[string]any{"permissions": lists}}
}

func TestBuildPermissions(t *testing.T) {
	cases := []struct {
		name    string
		entries []spec.Entry
		want    map[string]any
		dropped int
	}{
		{
			// A bare tool name covers the whole tool, which is
			// OpenCode's own simplest form.
			name:    "bare rules take the string form",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"allow": []any{"Read"}, "deny": []any{"Bash"}})},
			want:    map[string]any{"read": "allow", "bash": "deny"},
		},
		{
			// The colon convention is this project's prefix spelling.
			// OpenCode matches a bare glob against the command, and
			// its own examples write that as `git *`.
			name:    "a prefix rule becomes a glob pattern",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"allow": []any{"Bash(go test:*)"}})},
			want:    map[string]any{"bash": map[string]any{"go test *": "allow"}},
		},
		{
			// No colon means the author wrote an exact command, and
			// every character outside * and ? is literal to OpenCode.
			name:    "an exact command stays exact",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"deny": []any{"Bash(rm -rf /)"}})},
			want:    map[string]any{"bash": map[string]any{"rm -rf /": "deny"}},
		},
		{
			// A bare rule alongside scoped ones becomes the catch-all.
			// OpenCode is last-match-wins and asks for the catch-all
			// first, which is where "*" sorts.
			name: "a bare rule joins its scoped siblings as the catch-all",
			entries: []spec.Entry{settingsEntry("a", map[string]any{
				"ask":   []any{"Bash"},
				"allow": []any{"Bash(git:*)"},
				"deny":  []any{"Bash(rm:*)"},
			})},
			want: map[string]any{"bash": map[string]any{
				"*": "ask", "git *": "allow", "rm *": "deny",
			}},
		},
		{
			// OpenCode's `edit` covers edit, write and patch, so both
			// portable spellings land on it.
			name: "Write and Edit both land on edit",
			entries: []spec.Entry{settingsEntry("a", map[string]any{
				"deny": []any{"Write(.env*)", "Edit(secrets/**)"},
			})},
			want: map[string]any{"edit": map[string]any{
				".env*": "deny", "secrets/**": "deny",
			}},
		},
		{
			// Two lists claiming the same tool and pattern is a
			// conflict the author did not resolve. Take the most
			// restrictive, which is the only safe direction.
			name: "the most restrictive action wins a collision",
			entries: []spec.Entry{settingsEntry("a", map[string]any{
				"allow": []any{"Bash(rm:*)"},
				"deny":  []any{"Bash(rm:*)"},
			})},
			want: map[string]any{"bash": map[string]any{"rm *": "deny"}},
		},
		{
			// webfetch is typed as a bare action in OpenCode's schema,
			// with no pattern object, so a scoped rule has no form.
			name:    "a scoped rule on an action-only tool drops",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"allow": []any{"WebFetch(https://example.test)"}})},
			want:    nil,
			dropped: 1,
		},
		{
			name:    "a bare rule on an action-only tool maps",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"allow": []any{"WebFetch"}})},
			want:    map[string]any{"webfetch": "allow"},
		},
		{
			// OpenCode matches permission keys as wildcard patterns
			// against the underlying tool name, and registers an MCP
			// tool under its server name as prefix.
			name:    "an MCP rule maps onto the namespaced tool key",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"deny": []any{"mcp__github__list_issues"}})},
			want:    map[string]any{"github_list_issues": "deny"},
		},
		{
			// The vendor's own glob example matches `my-mcp_search`,
			// so a hyphenated server name passes through verbatim.
			name:    "a hyphenated MCP server name passes through",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"ask": []any{"mcp__my-mcp__search"}})},
			want:    map[string]any{"my-mcp_search": "ask"},
		},
		{
			// An MCP tool claimed by two lists resolves the same way a
			// built-in does.
			name: "the most restrictive action wins an MCP collision",
			entries: []spec.Entry{settingsEntry("a", map[string]any{
				"allow": []any{"mcp__github__create_issue"},
				"deny":  []any{"mcp__github__create_issue"},
			})},
			want: map[string]any{"github_create_issue": "deny"},
		},
		{
			// `mcp__github` names no tool, so it is not a portable MCP
			// rule at all. Whole-server denial needs OpenCode's own
			// `github_*` wildcard through x-opencode.permission.
			name:    "a whole-server MCP rule has no portable form",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"deny": []any{"mcp__github"}})},
			want:    nil,
			dropped: 1,
		},
		{
			name:    "an unknown tool drops",
			entries: []spec.Entry{settingsEntry("a", map[string]any{"allow": []any{"Telepathy"}})},
			want:    nil,
			dropped: 1,
		},
		{
			// One spec counts once however many of its rules drop, so
			// the coverage note reads per file rather than per rule.
			name: "a spec with several unmappable rules counts once",
			entries: []spec.Entry{settingsEntry("a", map[string]any{
				"allow": []any{"Telepathy", "WebSearch(kittens)"},
				"deny":  []any{"Read(src/**)"},
			})},
			want:    map[string]any{"read": map[string]any{"src/**": "deny"}},
			dropped: 1,
		},
		{
			name: "specs merge across files",
			entries: []spec.Entry{
				settingsEntry("a", map[string]any{"allow": []any{"Read"}}),
				settingsEntry("b", map[string]any{"deny": []any{"Bash(rm:*)"}}),
			},
			want: map[string]any{"read": "allow", "bash": map[string]any{"rm *": "deny"}},
		},
		{
			name:    "no permissions at all",
			entries: []spec.Entry{{Kind: spec.KindSettings, Name: "a", Meta: map[string]any{"model": "x"}}},
			want:    nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, dropped := buildPermissions(tc.entries, emit.DiscardNotes)
			if !reflect.DeepEqual(asJSON(t, got), asJSON(t, tc.want)) {
				t.Errorf("buildPermissions() = %#v, want %#v", got, tc.want)
			}
			if dropped != tc.dropped {
				t.Errorf("dropped = %d, want %d", dropped, tc.dropped)
			}
		})
	}
}

// TestBuildPermissions_NativeOverrideWinsPerTool mirrors the escape
// hatch kilo and augment already give: an author who writes OpenCode's
// own spelling is presumed to mean it, and it replaces the translated
// rules for that tool without wiping the others.
func TestBuildPermissions_NativeOverrideWinsPerTool(t *testing.T) {
	entries := []spec.Entry{{
		Kind: spec.KindSettings,
		Name: "a",
		Meta: map[string]any{
			"permissions": map[string]any{
				"allow": []any{"Bash(git:*)", "Read"},
			},
			"x-opencode": map[string]any{
				"permission": map[string]any{
					"bash": map[string]any{"*": "deny"},
				},
			},
		},
	}}
	got, dropped := buildPermissions(entries, emit.DiscardNotes)
	want := map[string]any{
		"bash": map[string]any{"*": "deny"},
		"read": "allow",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildPermissions() = %#v, want %#v", got, want)
	}
	if dropped != 0 {
		t.Errorf("dropped = %d, want 0", dropped)
	}
}

// TestEmit_WritesPermissionIntoProjectConfig is the end-to-end check
// that the map reaches opencode.json rather than only the builder.
func TestEmit_WritesPermissionIntoProjectConfig(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{settingsEntry("base", map[string]any{
		"allow": []any{"Read"},
		"deny":  []any{"Bash(rm:*)"},
	})}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	doc := projectConfig(t, dir)
	perms, ok := doc["permission"].(map[string]any)
	if !ok {
		t.Fatalf("no permission key in opencode.json: %#v", doc)
	}
	if perms["read"] != "allow" {
		t.Errorf("read = %#v, want allow", perms["read"])
	}
	bash, _ := perms["bash"].(map[string]any)
	if bash["rm *"] != "deny" {
		t.Errorf("bash = %#v, want rm * deny", perms["bash"])
	}
}

// TestEmit_WritesMCPDenyIntoProjectConfig is the end-to-end form of
// #947: the deny the user committed has to reach opencode.json, not a
// coverage note. OpenCode defaults most permissions to allow, so a
// dropped rule leaves the MCP tool runnable.
func TestEmit_WritesMCPDenyIntoProjectConfig(t *testing.T) {
	dir := testutil.TempCwd(t)
	t.Cleanup(emit.ResetCoverageNotes)
	entries := []spec.Entry{settingsEntry("base", map[string]any{
		"allow": []any{"Read"},
		"deny":  []any{"mcp__github__create_issue"},
	})}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	perms, ok := projectConfig(t, dir)["permission"].(map[string]any)
	if !ok {
		t.Fatalf("no permission key in opencode.json")
	}
	if perms["github_create_issue"] != "deny" {
		t.Errorf("github_create_issue = %#v, want deny", perms["github_create_issue"])
	}
}

// TestPermissionNote_DoesNotClaimOpenCodeLacksAnMCPKey guards the
// regression #947 was filed for. The note used to read "including
// every mcp__ rule", which is false: OpenCode matches permission keys
// as wildcard patterns against the underlying tool name, so
// `<server>_<tool>` is a key. Only a whole-server rule stays out of
// reach, and the note has to say that much and no more.
func TestPermissionNote_DoesNotClaimOpenCodeLacksAnMCPKey(t *testing.T) {
	if strings.Contains(permissionUnmappableReason, "every mcp__ rule") {
		t.Errorf("note still claims every mcp__ rule drops: %s", permissionUnmappableReason)
	}
	for _, want := range []string{"whole-server", "x-opencode.permission"} {
		if !strings.Contains(permissionUnmappableReason, want) {
			t.Errorf("expected note to mention %q, got: %s", want, permissionUnmappableReason)
		}
	}
}

// TestEmit_NotesRulesWithNoOpenCodeKey keeps the unmappable rules
// visible instead of dropping them in silence, the failure #917 was
// filed for.
func TestEmit_NotesRulesWithNoOpenCodeKey(t *testing.T) {
	testutil.TempCwd(t)
	t.Cleanup(emit.ResetCoverageNotes)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })

	entries := []spec.Entry{settingsEntry("base", map[string]any{
		"deny": []any{"WebSearch(kittens)"},
	})}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()

	note := buf.String()
	for _, want := range []string{"`permissions`", "opencode", "x-opencode"} {
		if !strings.Contains(note, want) {
			t.Errorf("expected coverage note to mention %q, got: %s", want, note)
		}
	}
}

func TestPermissionWidening_SiblingNativeEditOverridesWrite(t *testing.T) {
	settings := []spec.Entry{
		{Kind: spec.KindSettings, Path: "settings/write.yaml", Meta: map[string]any{"permissions": map[string]any{"allow": []any{"Write"}}}},
		{Kind: spec.KindSettings, Path: "settings/native.yaml", Meta: map[string]any{"x-opencode": map[string]any{"permission": map[string]any{"edit": "deny"}}}},
	}
	if err := reportPermissionWidening(settings, "error", emit.DiscardNotes); err != nil {
		t.Errorf("unused portable widening failed: %v", err)
	}
	permissions, _ := buildPermissions(settings, emit.DiscardNotes)
	if permissions["edit"] != "deny" {
		t.Errorf("effective edit = %#v, want deny", permissions["edit"])
	}
}

func TestEmit_PermissionWideningNotesStayWithTheirSessions(t *testing.T) {
	testutil.TempCwd(t)
	var oneWarnings, twoWarnings strings.Builder
	one, two := emit.NewNotes(&oneWarnings), emit.NewNotes(&twoWarnings)
	render := func(notes *emit.Notes, source string) {
		t.Helper()
		entry := settingsEntry("base", map[string]any{"deny": []any{"Write"}})
		entry.Path = source
		sess := emit.NewSession(notes)
		sess.StartWritesOnlyCapture()
		if err := New().Emit(sess, spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
			t.Fatal(err)
		}
		sess.StopCapture()
	}

	render(one, "settings/one.yaml")
	render(two, "settings/two.yaml")
	one.FlushCoverageNotes()
	two.FlushCoverageNotes()
	if got := oneWarnings.String(); !strings.Contains(got, "settings/one.yaml: permissions.deny rule Write") || strings.Contains(got, "settings/two.yaml") {
		t.Errorf("first render's notes = %q, want only its own widening note", got)
	}
	if got := twoWarnings.String(); !strings.Contains(got, "settings/two.yaml: permissions.deny rule Write") || strings.Contains(got, "settings/one.yaml") {
		t.Errorf("second render's notes = %q, want only its own widening note", got)
	}
}
