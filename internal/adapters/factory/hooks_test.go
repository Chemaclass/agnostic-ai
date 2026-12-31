package factory

import (
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestEmit_Hooks_NoWrapperKey confirms the rendered document is
// `{"<Event>": [...]}` with no surrounding `"hooks"` key: "Standalone
// `hooks.json` files are keyed directly by event name"
// (docs.factory.com/harness/hooks). Every Claude-shaped hook target
// (claude, codex, gemini, qoder, openhands) nests the same shape under
// that key, so this is Factory's one structural divergence, shared
// only with Windsurf/Devin CLI's `.devin/hooks.v1.json` (#629).
func TestEmit_Hooks_NoWrapperKey(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "matcher": "Execute", "command": "./scripts/audit-git-command.sh"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".factory/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	if _, wrapped := doc["hooks"]; wrapped {
		t.Errorf("hooks.json must not carry a top-level \"hooks\" wrapper key:\n%s", raw)
	}
	pre, ok := doc["PreToolUse"].([]any)
	if !ok || len(pre) != 1 {
		t.Fatalf("expected PreToolUse at the top level:\n%s", raw)
	}
}

// TestEmit_Hooks_MatcherGroupShape confirms a command hook renders
// `{matcher, hooks: [{type: "command", command, timeout}]}` per
// matcher group, the vendor's own documented example shape.
func TestEmit_Hooks_MatcherGroupShape(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Execute",
			"command": "./scripts/audit-git-command.sh", "timeout": 30,
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".factory/hooks.json"))
	for _, want := range []string{
		`"matcher": "Execute"`, `"type": "command"`,
		`"command": "./scripts/audit-git-command.sh"`, `"timeout": 30`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// TestEmit_Hooks_OmitsTimeoutWhenAbsent confirms an unset timeout
// leaves the field off the rendered entry, so Droid CLI's own default
// (60 seconds) applies rather than an emitted zero.
func TestEmit_Hooks_OmitsTimeoutWhenAbsent(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "command": "./check.sh"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".factory/hooks.json"))
	if strings.Contains(got, "timeout") {
		t.Errorf("expected no timeout key when absent from the spec:\n%s", got)
	}
}

func TestEmit_Hooks_ExactAliasesKeepTheirMatcherWithoutCoverageNotes(t *testing.T) {
	for _, matcher := range []string{"Bash", "Write", "WebFetch"} {
		t.Run(matcher, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			notes, buf := adaptertest.NewNotes()
			entries := []spec.Entry{
				{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "matcher": matcher, "command": "echo ran"}},
			}
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			got := adaptertest.ReadFile(t, filepath.Join(dir, ".factory/hooks.json"))
			if !strings.Contains(got, `"matcher": "`+matcher+`"`) {
				t.Errorf("matcher %q was changed: %s", matcher, got)
			}
			notes.FlushCoverageNotes()
			if got := buf.String(); got != "" {
				t.Errorf("supported exact alias raised a coverage note: %s", got)
			}
		})
	}
}

// TestEmit_Hooks_MatchingFactoryVocabularyNoNote confirms a matcher
// that already spells Droid CLI's own tool name (Execute, in place of
// Claude's Bash) raises no coverage note.
func TestEmit_Hooks_MatchingFactoryVocabularyNoNote(t *testing.T) {
	testutil.TempCwd(t)
	notes := emit.NewNotes(io.Discard)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "fmt", Meta: map[string]any{"event": "PreToolUse", "matcher": "Execute", "command": "echo ran"}},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if got := notes.PendingCapabilityWarningsCount(); got != 0 {
		t.Errorf("expected no coverage note for a Factory-native matcher, got %d pending warnings", got)
	}
}

// TestEmit_Hooks_FileOverride confirms outputs.factory.hooks-file
// redirects the output.
func TestEmit_Hooks_FileOverride(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{Outputs: map[string]config.Output{"factory": {HooksFile: "vendor/factory/hooks.json"}}}
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "check", Meta: map[string]any{"event": "PreToolUse", "command": "./check.sh"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "vendor/factory/hooks.json")); err != nil {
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
	if _, err := os.Stat(filepath.Join(dir, ".factory/hooks.json")); !os.IsNotExist(err) {
		t.Errorf("expected no hooks.json without any hook specs, err=%v", err)
	}
}

// A hook entry sync did not write stays beside the emitted ones (#1858).
func TestEmit_Hooks_KeepsHandWrittenEntries(t *testing.T) {
	dir := testutil.TempCwd(t)

	path := filepath.Join(dir, ".factory/hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"hooksDisabled":false,"SessionEnd":[{"matcher":"","hooks":[{"type":"command","command":"echo hand-written > out 2>&1"}]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "on-pre", Meta: map[string]any{"event": "PreToolUse", "command": "echo pre < input"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, path)
	for _, want := range []string{`"hooksDisabled": false`, `"PreToolUse"`, "echo hand-written > out 2>&1", "echo pre < input"} {
		if !strings.Contains(got, want) {
			t.Errorf("hooks.json missing %q:\n%s", want, got)
		}
	}
}

// TestEmit_Hooks_MultipleEventsPreserveVendorOrder confirms events
// render in the vendor's own documented Event Reference order
// regardless of spec authoring order, so sync --check stays stable.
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
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".factory/hooks.json"))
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

// TestEmit_Hooks_NoEventDropsEntry confirms a hook spec missing
// `event:` produces no output rather than a malformed entry.
func TestEmit_Hooks_NoEventDropsEntry(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "no-event", Meta: map[string]any{"command": "echo hi"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".factory/hooks.json")); !os.IsNotExist(err) {
		t.Errorf("expected no hooks.json for a hook spec with no event, err=%v", err)
	}
}

func TestEmit_Hooks_CommandRegexSplitsGroups(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "git", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Execute", "command": "./guard.sh",
			"x-factory": map[string]any{"commandRegex": "^git "},
		}},
		{Kind: spec.KindHook, Name: "plain", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Execute", "command": "./unfiltered.sh",
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".factory/hooks.json"))
	if strings.Count(got, `"matcher"`) != 2 || strings.Count(got, `"commandRegex"`) != 1 || !strings.Contains(got, `"^git "`) {
		t.Errorf("want one plain group and one group with commandRegex:\n%s", got)
	}
	plain, filtered := strings.Index(got, "./unfiltered.sh"), strings.Index(got, "./guard.sh")
	if plain < 0 || filtered <= plain {
		t.Errorf("want the plain group before the regex group:\n%s", got)
	}
}

func TestEmit_Hooks_WritesOnFailureAndPreserveRiskLevel(t *testing.T) {
	dir := testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{
			"event": "PreToolUse", "matcher": "Execute", "command": "./guard.sh", "failClosed": true,
			"x-factory": map[string]any{"preserveRiskLevel": true},
		}},
		{Kind: spec.KindHook, Name: "log", Meta: map[string]any{
			"event": "PostToolUse", "matcher": "Execute", "command": "./log.sh",
			"x-factory": map[string]any{"onFailure": "continue"},
		}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	var doc map[string][]struct {
		Hooks []map[string]any `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, filepath.Join(dir, ".factory/hooks.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	guard := doc["PreToolUse"][0].Hooks[0]
	if guard["onFailure"] != "block" || guard["preserveRiskLevel"] != true {
		t.Errorf("failClosed and x-factory.preserveRiskLevel must reach the entry: %v", guard)
	}
	if log := doc["PostToolUse"][0].Hooks[0]; log["onFailure"] != "continue" || log["preserveRiskLevel"] != nil {
		t.Errorf("x-factory.onFailure passes through: %v", log)
	}
}

func TestEmit_Hooks_NotesWhereFactoryIgnoresTheFailureSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		meta     map[string]any
		wantNote string
	}{
		"failClosed on Stop":               {map[string]any{"event": "Stop", "failClosed": true}, "`failClosed`"},
		"failClosed on SessionStart":       {map[string]any{"event": "SessionStart", "failClosed": true}, "`failClosed`"},
		"preserveRiskLevel on PostToolUse": {map[string]any{"event": "PostToolUse", "x-factory": map[string]any{"preserveRiskLevel": true}}, "`x-factory.preserveRiskLevel`"},
		"failClosed on PreCompact is kept": {map[string]any{"event": "PreCompact", "failClosed": true}, ""},
		"preserveRiskLevel on PreToolUse":  {map[string]any{"event": "PreToolUse", "x-factory": map[string]any{"preserveRiskLevel": true}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			testutil.TempCwd(t)
			notes, buf := adaptertest.NewNotes()
			meta := map[string]any{"command": "./guard.sh"}
			maps.Copy(meta, tc.meta)
			entry := spec.Entry{Kind: spec.KindHook, Name: "guard", Meta: meta}
			if err := New().Emit(emit.NewSession(notes), spec.NewBundle([]spec.Entry{entry}), &config.Config{}, false); err != nil {
				t.Fatal(err)
			}
			notes.FlushCoverageNotes()
			note := buf.String()
			if tc.wantNote == "" && strings.Contains(note, "failClosed") || tc.wantNote == "" && strings.Contains(note, "preserveRiskLevel") {
				t.Errorf("no note expected: %s", note)
			}
			if tc.wantNote != "" && !strings.Contains(note, tc.wantNote) {
				t.Errorf("note must name %s: %s", tc.wantNote, note)
			}
		})
	}
}

// Droid runs a hook in its current folder, and FACTORY_PROJECT_DIR names
// that folder, so a project script is found from the Git root.
func TestEmit_Hooks_ProjectScriptRunsFromASubfolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the command with /bin/sh")
	}
	for _, nested := range []string{"", "my pkg"} {
		t.Run("project at "+cmp.Or(nested, "the root"), func(t *testing.T) {
			repo := testutil.TempCwd(t)
			if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			project := filepath.Join(repo, nested)
			sub := filepath.Join(project, "sub")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(project)
			writeScript(t, filepath.Join(".agnostic-ai", "scripts", "guard.sh"), "#!/bin/sh\nexit 2\n")

			command := emittedCommand(t, `"$CLAUDE_PROJECT_DIR/.agnostic-ai/scripts/guard.sh"`)

			run := exec.Command("/bin/sh", "-c", command)
			run.Dir = sub
			run.Env = append(os.Environ(), "FACTORY_PROJECT_DIR="+sub)
			out, err := run.CombinedOutput()
			if run.ProcessState.ExitCode() != 2 {
				t.Errorf("%s: %v\n%s\nwant the script's exit 2", command, err, out)
			}
		})
	}
}

// Git gives no root when it is not installed or refuses the folder, as in a
// container where another user owns it.
func TestEmit_Hooks_ProjectScriptRunsWhenGitGivesNoRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the command with /bin/sh")
	}
	for _, nested := range []string{"", "my pkg"} {
		repo := testutil.TempCwd(t)
		if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
		project := filepath.Join(repo, nested)
		if err := os.MkdirAll(project, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(project)
		writeScript(t, filepath.Join(".agnostic-ai", "scripts", "guard.sh"), "#!/bin/sh\nexit 2\n")

		command := emittedCommand(t, `"$CLAUDE_PROJECT_DIR/.agnostic-ai/scripts/guard.sh"`)

		for name, env := range map[string]string{
			"git not installed": "PATH=" + t.TempDir(),
			"git refuses":       "GIT_DIR=" + filepath.Join(repo, "missing"),
		} {
			run := exec.Command("/bin/sh", "-c", command)
			run.Dir = project
			run.Env = append(os.Environ(), "FACTORY_PROJECT_DIR="+project, env)
			out, err := run.CombinedOutput()
			if run.ProcessState.ExitCode() != 2 {
				t.Errorf("project at %q, %s: %s: %v\n%s\nwant the script's exit 2", nested, name, command, err, out)
			}
		}
	}
}

// Outside a Git repository the launch folder is the only root Droid names.
func TestEmit_Hooks_ProjectRootOutsideGit(t *testing.T) {
	testutil.TempCwd(t)

	command := emittedCommand(t, `"$CLAUDE_PROJECT_DIR/scripts/guard.sh"`)

	if want := `"${FACTORY_PROJECT_DIR}/scripts/guard.sh"`; command != want {
		t.Errorf("command = %s, want %s", command, want)
	}
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func emittedCommand(t *testing.T, command string) string {
	t.Helper()
	entries := []spec.Entry{{Kind: spec.KindHook, Name: "guard", Meta: map[string]any{"event": "PreToolUse", "command": command}}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	var doc map[string][]struct {
		Hooks []struct{ Command string } `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(adaptertest.ReadFile(t, ".factory/hooks.json")), &doc); err != nil {
		t.Fatal(err)
	}
	return doc["PreToolUse"][0].Hooks[0].Command
}
