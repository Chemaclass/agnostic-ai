package claude

import (
	"encoding/json"
	"maps"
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

// Project rejections belong in settings, not in each .mcp.json server.
func TestEmit_MCP_DisabledUsesProjectRejection(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	notes, buf := adaptertest.NewNotes()

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx", "disabled": true}},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	fs := parsed["mcpServers"].(map[string]any)["fs"].(map[string]any)
	if _, ok := fs["disabled"]; ok {
		t.Errorf("claude has no file-based disable key; must not emit one: %s", raw)
	}

	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "`disabled`") {
		t.Errorf("unexpected field no-op note: %s", buf.String())
	}
	raw, err = os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"disabledMcpjsonServers"`) || !strings.Contains(string(raw), `"fs"`) {
		t.Errorf("missing rejection: %s", raw)
	}
}

// "Only honored for hooks declared in skill frontmatter; ignored in
// settings files and agent frontmatter" (code.claude.com/docs/en/hooks).
// This adapter's only hook sink is `.claude/settings.json`, so `once`
// still emits (the bytes round-trip) but never takes effect there (#1078).
func TestEmit_Hook_OnceNotesFieldNoOp(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	notes, buf := adaptertest.NewNotes()

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "boot", Meta: map[string]any{
			"event": "SessionStart", "command": "echo hi", "once": true,
		}},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"once": true`) {
		t.Errorf("expected once to still emit, got %s", raw)
	}

	notes.FlushCoverageNotes()
	if !strings.Contains(buf.String(), "once") {
		t.Errorf("expected a once field no-op note, got: %q", buf.String())
	}
}

func TestEmit_Hook_FailClosedNotesIgnoredFailuresAndPreservesNativeKey(t *testing.T) {
	cases := []struct {
		name       string
		event      string
		meta       map[string]any
		wantNote   bool
		wantAction string
	}{
		{"stop", "Stop", nil, true, "PreToolUse"},
		{"subagent stop", "SubagentStop", nil, true, "PreToolUse"},
		{"task completed", "TaskCompleted", nil, true, "PreToolUse"},
		{"teammate idle", "TeammateIdle", nil, true, "PreToolUse"},
		{"async", "PreToolUse", map[string]any{"async": true}, true, "synchronous"},
		{"async rewake", "PostToolUse", map[string]any{"asyncRewake": true}, true, "synchronous"},
		{"permission request", "PermissionRequest", nil, false, ""},
		{"pre tool use", "PreToolUse", nil, false, ""},
		{"false async flags", "PreToolUse", map[string]any{"async": false, "asyncRewake": false}, false, ""},
		{"http async field is not emitted", "PreToolUse", map[string]any{"type": "http", "url": "https://example.test/check", "async": true}, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			testutil.TempCwd(t)
			notes, buf := adaptertest.NewNotes()
			meta := map[string]any{"event": c.event, "command": "guard.sh", "failClosed": true}
			maps.Copy(meta, c.meta)
			entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: meta}
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(".claude/settings.json")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"onFailure": "block"`) {
				t.Errorf("onFailure must remain for import round trips: %s", raw)
			}
			notes.FlushCoverageNotes()
			note := buf.String()
			if got := strings.Contains(note, "`failClosed`"); got != c.wantNote {
				t.Errorf("failClosed note = %t, want %t: %s", got, c.wantNote, note)
			}
			if c.wantNote && !strings.Contains(note, c.wantAction) {
				t.Errorf("note must give an action containing %q: %s", c.wantAction, note)
			}
		})
	}
}

func TestEmit_Hook_FailClosedFalseDoesNotNoteIgnoredFailures(t *testing.T) {
	testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()
	entry := spec.Entry{Kind: spec.KindHook, Name: "stop", Meta: map[string]any{
		"event": "Stop", "command": "guard.sh", "failClosed": false,
	}}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(".claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"onFailure"`) {
		t.Errorf("false failClosed must keep the native default: %s", raw)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "`failClosed`") {
		t.Errorf("false failClosed must not produce a note: %s", buf.String())
	}
}

// code.claude.com/docs/en/hooks lists the handler types each event runs
// and evaluates `if` only on tool events.
func TestEmit_Hook_NotesHandlersTheirEventCannotRun(t *testing.T) {
	cases := []struct {
		name string
		meta map[string]any
		want string
	}{
		{"prompt on SessionStart", map[string]any{"event": "SessionStart", "type": "prompt", "prompt": "Summarize."}, "prompt hooks"},
		{"prompt on Interrupt", map[string]any{"event": "Interrupt", "type": "prompt", "prompt": "Summarize."}, "prompt hooks"},
		{"prompt on SessionEnd", map[string]any{"event": "SessionEnd", "type": "prompt", "prompt": "Summarize."}, "prompt hooks"},
		{"http on SessionStart", map[string]any{"event": "SessionStart", "type": "http", "url": "https://example.test/h"}, "http hooks"},
		{"http on Setup", map[string]any{"event": "Setup", "type": "http", "url": "https://example.test/h"}, "http hooks"},
		{"mcp_tool on Setup", map[string]any{"event": "Setup", "type": "mcp_tool", "server": "s", "tool": "t"}, "mcp_tool hooks on Setup"},
		{"if on Stop", map[string]any{"event": "Stop", "command": "echo hi", "if": "Bash(git *)"}, "`if`"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			notes, buf := adaptertest.NewNotes()
			entries := []spec.Entry{{Kind: spec.KindHook, Name: "h", Meta: tc.meta}}
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(".claude/settings.json")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"`+tc.meta["event"].(string)+`"`) {
				t.Errorf("hook no longer written: %s", raw)
			}
			notes.FlushCoverageNotes()
			if !strings.Contains(buf.String(), tc.want) {
				t.Errorf("note = %q, want it to mention %s", buf.String(), tc.want)
			}
		})
	}
}

func TestEmit_Hook_NoNoteForHandlersTheirEventRuns(t *testing.T) {
	metas := []map[string]any{
		{"event": "PreToolUse", "type": "prompt", "prompt": "Check."},
		{"event": "PermissionRequest", "type": "prompt", "prompt": "Check."},
		{"event": "SessionStart", "type": "mcp_tool", "server": "s", "tool": "t"},
		{"event": "SessionEnd", "type": "http", "url": "https://example.test/h"},
		{"event": "PostToolUse", "command": "echo hi", "if": "Bash(git *)"},
		{"event": "PermissionDenied", "type": "http", "url": "https://example.test/h", "if": "Bash(git *)"},
		{"event": "FutureEvent", "type": "prompt", "prompt": "Check.", "if": "Bash(git *)"},
	}
	testutil.Chdir(t, t.TempDir())
	notes, buf := adaptertest.NewNotes()
	var entries []spec.Entry
	for i, meta := range metas {
		entries = append(entries, spec.Entry{Kind: spec.KindHook, Name: string(rune('a' + i)), Meta: meta})
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	notes.FlushCoverageNotes()
	if strings.Contains(buf.String(), "`type`") || strings.Contains(buf.String(), "`if`") {
		t.Errorf("unexpected note: %q", buf.String())
	}
}

func TestEmit_SettingsNotesStayWithTheirSessions(t *testing.T) {
	testutil.TempCwd(t)
	var firstWarnings, secondWarnings strings.Builder
	first := emit.NewNotes(&firstWarnings)
	second := emit.NewNotes(&secondWarnings)
	render := func(notes *emit.Notes, effort int) {
		t.Helper()
		sess := emit.NewSession(notes)
		sess.StartWritesOnlyCapture()
		bundle := spec.NewBundle([]spec.Entry{settingsEntry(map[string]any{"model": "sonnet", "effort": effort})})
		if err := New().Emit(sess, bundle, &config.Config{}, false); err != nil {
			t.Fatal(err)
		}
		sess.StopCapture()
	}

	render(first, 919283)
	render(second, 712843)
	first.FlushCoverageNotes()
	second.FlushCoverageNotes()
	if got := firstWarnings.String(); !strings.Contains(got, "919283") || strings.Contains(got, "712843") {
		t.Errorf("first render's notes = %q, want only its own rejected effort", got)
	}
	if got := secondWarnings.String(); !strings.Contains(got, "712843") || strings.Contains(got, "919283") {
		t.Errorf("second render's notes = %q, want only its own rejected effort", got)
	}
}

func TestEmit_ChecksProjectSkillAndCommandFrontmatterAfterRendering(t *testing.T) {
	for _, tc := range []struct {
		name      string
		size      int
		user      bool
		unmanaged bool
		warn      bool
	}{
		{name: "at limit", size: 65536},
		{name: "one byte over", size: 65537, warn: true},
		{name: "user", size: 65537, user: true},
		{name: "unmanaged", size: 65537, unmanaged: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			notes, buf := adaptertest.NewNotes()
			sess := emit.NewSession(notes)
			if tc.user {
				sess.SetUserTier()
			}
			const skillPath = ".claude/skills/check/SKILL.md"
			const commandPath = ".claude/commands/inspect.md"
			if tc.unmanaged {
				sess.SetUnmanaged([]string{skillPath, commandPath})
			}
			description := strings.Repeat("x", tc.size-len("\ndescription: "))
			meta := map[string]any{"description": "short", "x-claude": map[string]any{"description": description}}
			entries := []spec.Entry{
				{Kind: spec.KindSkill, Name: "check", Meta: meta, Body: "Check."},
				{Kind: spec.KindCommand, Name: "inspect", Meta: meta, Body: "Inspect."},
			}
			if err := New().Emit(sess, spec.NewBundle(entries), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			notes.FlushCoverageNotes()
			for _, entry := range entries {
				if got := notes.OmittedEntry(target, entry.Kind, entry.Name); got != tc.warn {
					t.Errorf("%s omitted = %v, want %v", entry.Name, got, tc.warn)
				}
				prefix := string(entry.Kind) + " " + entry.Name + " has "
				if strings.Contains(buf.String(), prefix) != tc.warn || tc.warn && !strings.Contains(buf.String(), prefix+"65537 bytes of frontmatter") {
					t.Errorf("unexpected frontmatter report for %s: %s", entry.Name, buf.String())
				}
			}
			if !tc.unmanaged {
				for _, path := range []string{skillPath, commandPath} {
					front, _, _, ok := spec.SplitRawFrontmatter([]byte(readFileT(t, path)))
					if !ok || len(front) != tc.size {
						t.Errorf("%s frontmatter = %d bytes, want %d", path, len(front), tc.size)
					}
				}
			}
		})
	}
}
