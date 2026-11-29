package cli

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestValidate_FlagsUnknownHookEvent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "fmt.yaml"),
		"name: fmt\nevent: BogusEvent\nmatcher: \"Edit\"\ncommand: \"echo hi\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	// validate exits non-zero once it reports an issue (#617); these
	// fixtures all carry one on purpose.
	if err := root.Execute(); err == nil {
		t.Error("validate reported an issue and exited 0")
	}
	got := out.String()
	if !strings.Contains(got, "unknown hook event") {
		t.Errorf("expected unknown-event message, got: %s", got)
	}
	if !strings.Contains(got, "BogusEvent") {
		t.Errorf("expected the offending event echoed, got: %s", got)
	}
	if !strings.Contains(got, "supported events:") {
		t.Errorf("expected the supported list, got: %s", got)
	}
}

// Three tools know 58 events between them: listing them all made one
// line of about 900 characters.
func TestValidate_UnknownHookEventMessageStaysShort(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, cursor, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "bad.yaml"), "event: Bogus\ncommand: echo hi\n")
	testutil.Chdir(t, dir)

	out, err := runCLI(t, "validate")
	if err == nil {
		t.Fatalf("validate passed an unknown hook event:\n%s", out)
	}
	var message string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "unknown hook event") {
			message = line
		}
	}
	if message == "" || len(message) >= 300 {
		t.Errorf("want an unknown-event line under 300 characters, got %d:\n%s", len(message), out)
	}
	for _, want := range []string{`"Bogus"`, "+53 more", "on:", hookEventsFullList} {
		if !strings.Contains(message, want) {
			t.Errorf("message lacks %q:\n%s", want, message)
		}
	}
	if strings.Contains(message, "http") {
		t.Errorf("message links a page, and no page lists every event:\n%s", message)
	}

	// The command the message names must print the names it left out.
	t.Cleanup(func() { verbosity = levelDefault })
	out, err = runCLI(t, "validate", "-v")
	if err == nil {
		t.Fatalf("validate -v passed an unknown hook event:\n%s", out)
	}
	for _, want := range []string{"ConfigChange", "PreToolUse", "beforeShellExecution", "workspaceOpen"} {
		if !strings.Contains(out, want) {
			t.Errorf("validate -v does not list %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "more (") {
		t.Errorf("validate -v still cut the list:\n%s", out)
	}
}

func TestValidate_AcceptsKnownHookEvent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "fmt.yaml"),
		"name: fmt\nevent: PostToolUse\nmatcher: \"Edit\"\ncommand: \"echo hi\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	// This fixture is clean, so validate must still exit 0.
	if err := root.Execute(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	got := out.String()
	if regexp.MustCompile(`issues? found`).MatchString(got) {
		t.Errorf("expected no issues for valid hook event, got: %s", got)
	}
}

func TestValidate_HookEventGeminiSubsetUnknownToClaude(t *testing.T) {
	// Gemini supports BeforeTool; Claude does not. With both targets
	// enabled, BeforeTool should validate as ok because the union
	// covers it.
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n  - gemini\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "before.yaml"),
		"name: before\nevent: BeforeTool\nmatcher: \"\"\ncommand: \"echo hi\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	// This fixture is clean, so validate must still exit 0.
	if err := root.Execute(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	got := out.String()
	if strings.Contains(got, "unknown hook event") {
		t.Errorf("union of targets should accept BeforeTool, got: %s", got)
	}
}

// geminicli.com/docs/reference/configuration documents 11 hook events;
// hookEventsByTarget tracked only 4. The emitter passes `event:` through
// verbatim (a generic passthrough, confirmed in gemini.go's buildHooks),
// so the other 7 already worked and validate flagged them as unknown by
// mistake (#537).
func TestValidate_AcceptsAllDocumentedGeminiHookEvents(t *testing.T) {
	events := []string{
		"BeforeTool", "AfterTool",
		"BeforeAgent", "AfterAgent",
		"Notification",
		"SessionStart", "SessionEnd",
		"PreCompress",
		"BeforeModel", "AfterModel",
		"BeforeToolSelection",
	}
	for _, event := range events {
		t.Run(event, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
				"version: 1\ntargets:\n  - gemini\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "h.yaml"),
				"name: h\nevent: "+event+"\nmatcher: \"\"\ncommand: \"true\"\n")
			testutil.Chdir(t, dir)

			root := NewRootCmd("test")
			root.SetArgs([]string{"validate"})
			out := &bytes.Buffer{}
			root.SetOut(out)
			root.SetErr(&bytes.Buffer{})
			if err := root.Execute(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			got := out.String()
			if strings.Contains(got, "unknown hook event") {
				t.Errorf("gemini documents %q; validate should accept it, got: %s", event, got)
			}
		})
	}
}

func TestValidate_AcceptsClaudeDirectoryAddedHookEvent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "h.yaml"),
		"name: h\nevent: DirectoryAdded\ncommand: \"true\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if strings.Contains(out.String(), "unknown hook event") {
		t.Errorf("DirectoryAdded is a documented Claude event: %s", out.String())
	}
}

// code.claude.com/docs/en/hooks documents PreModelSwitch and
// PostModelSwitch (Claude Code v2.1.251); hookEventsByTarget tracked
// neither. The emitter passes `event:` through verbatim, so both
// already worked and validate flagged them as unknown by mistake (#660).
func TestValidate_AcceptsClaudeModelSwitchHookEvents(t *testing.T) {
	for _, event := range []string{"PreModelSwitch", "PostModelSwitch"} {
		t.Run(event, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
				"version: 1\ntargets:\n  - claude\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "h.yaml"),
				"name: h\nevent: "+event+"\ncommand: \"true\"\n")
			testutil.Chdir(t, dir)

			root := NewRootCmd("test")
			root.SetArgs([]string{"validate"})
			out := &bytes.Buffer{}
			root.SetOut(out)
			root.SetErr(&bytes.Buffer{})
			if err := root.Execute(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if strings.Contains(out.String(), "unknown hook event") {
				t.Errorf("%s is a documented Claude event: %s", event, out.String())
			}
		})
	}
}

// learn.chatgpt.com/docs/hooks documents Interrupt ("When you interrupt
// an active turn"); hookEventsByTarget tracked only 10 codex events.
// The emitter passes `event:` through verbatim, so Interrupt already
// worked and validate flagged it as unknown by mistake (#660).
func TestValidate_AcceptsCodexInterruptHookEvent(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - codex\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "h.yaml"),
		"name: h\nevent: Interrupt\ncommand: \"true\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if strings.Contains(out.String(), "unknown hook event") {
		t.Errorf("Interrupt is a documented Codex event: %s", out.String())
	}
}

// docs.qoder.com/cli/hooks-reference's own Event Types table carries 27
// rows; hookEventsByTarget tracked the 23 on the older grouped
// `/cli/hooks` page. The emitter passes `event:` through verbatim, so
// all four already worked and validate flagged them as unknown by
// mistake (#744).
func TestValidate_AcceptsQoderTaskAndSetupHookEvents(t *testing.T) {
	for _, event := range []string{"TaskCreated", "TaskCompleted", "TeammateIdle", "Setup"} {
		t.Run(event, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
				"version: 1\ntargets:\n  - qoder\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "h.yaml"),
				"name: h\nevent: "+event+"\ncommand: \"true\"\n")
			testutil.Chdir(t, dir)

			root := NewRootCmd("test")
			root.SetArgs([]string{"validate"})
			out := &bytes.Buffer{}
			root.SetOut(out)
			root.SetErr(&bytes.Buffer{})
			if err := root.Execute(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			if strings.Contains(out.String(), "unknown hook event") {
				t.Errorf("%s is a documented Qoder event: %s", event, out.String())
			}
		})
	}
}

func TestValidate_OrphanHookKindWarning(t *testing.T) {
	// aider + warp configured; neither emits hooks. The hook spec
	// is dead weight and validate should say so. (copilot gained
	// native hooks support in #629 and cline in #889, so neither can
	// stand in for a hook-less target here.)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - aider\n  - warp\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "fmt.yaml"),
		"name: fmt\nevent: PostToolUse\nmatcher: \"\"\ncommand: \"true\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out, notes := &bytes.Buffer{}, &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(notes)
	// lint and sync accept the spec, so validate notes it and passes.
	if err := root.Execute(); err != nil {
		t.Errorf("validate failed on a hook lint and sync accept: %v\n%s", err, out)
	}
	got := notes.String()
	if !strings.HasPrefix(got, "note: LINT004 "+filepath.Join(".agnostic-ai", "hooks", "fmt.yaml")+": hook spec not consumed by any enabled target; targets that support hooks: ") {
		t.Errorf("expected the dead-spec note, got: %s", got)
	}
	if !strings.Contains(got, "claude") || !strings.Contains(got, "codex") {
		t.Errorf("expected supporters list to include claude/codex, got: %s", got)
	}
}

// targetsSupportingKind[spec.KindMCP] is a hand-maintained mirror of
// each adapter's caps.Supports, used by validate's orphan-kind check
// and by sync --watch's incremental re-sync (affectedTargetsForKind).
// factory, qoder, and openhands gained native MCP support (target-audit
// 2026-08-01); a project with only one of them enabled and an MCP spec
// must not be flagged as orphaned, and (separately, exercised by the
// adapter packages) must actually re-sync on watch.
func TestValidate_MCPNotOrphanedOnNewlySupportedTargets(t *testing.T) {
	for _, target := range []string{"qoder", "factory", "openhands"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
				"version: 1\ntargets:\n  - "+target+"\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "fs.yaml"),
				"name: fs\ncommand: npx\n")
			testutil.Chdir(t, dir)

			root := NewRootCmd("test")
			root.SetArgs([]string{"validate"})
			out := &bytes.Buffer{}
			root.SetOut(out)
			root.SetErr(out)
			if err := root.Execute(); err != nil {
				t.Fatalf("validate: %v", err)
			}
			got := out.String()
			if strings.Contains(got, "mcp spec not consumed by any enabled target") {
				t.Errorf("%s now supports MCP; must not be flagged as orphaned, got: %s", target, got)
			}
		})
	}
}

func TestValidate_MissingHookEventField(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "broken.yaml"),
		"name: broken\nmatcher: \"\"\ncommand: \"true\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	// validate exits non-zero once it reports an issue (#617); these
	// fixtures all carry one on purpose.
	if err := root.Execute(); err == nil {
		t.Error("validate reported an issue and exited 0")
	}
	got := out.String()
	if !strings.Contains(got, "missing required 'event:' field") {
		t.Errorf("expected missing-event message, got: %s", got)
	}
}

func TestDoctor_ReportsMCPCommandResolution(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "fs.yaml"),
		"name: fs\ncommand: this-binary-does-not-exist-please\nargs:\n  - hi\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"doctor"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	// Doctor returns a non-nil error when drift is present (it always
	// is for a fresh project: no CLAUDE.md, etc.). The point of this
	// test is the MCP block in the printed output, not the exit code.
	_ = root.Execute()
	got := out.String()
	if !strings.Contains(got, "MCP command resolution:") {
		t.Errorf("expected MCP block, got: %s", got)
	}
	if !strings.Contains(got, "this-binary-does-not-exist-please") {
		t.Errorf("expected the missing command echoed, got: %s", got)
	}
}

func TestDoctor_SkipsMCPBlockWhenNoMCPSpecs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "x.md"),
		"---\nname: x\n---\nbody\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"doctor"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	_ = root.Execute()
	got := out.String()
	if strings.Contains(got, "MCP command resolution:") {
		t.Errorf("expected no MCP block without MCP specs, got: %s", got)
	}
}

func TestDoctor_HTTPMCPSkippedFromCommandResolution(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "remote.yaml"),
		"name: remote\nurl: https://example.com/mcp\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"doctor"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	_ = root.Execute()
	got := out.String()
	if strings.Contains(got, "MCP command resolution:") {
		t.Errorf("HTTP MCP without command should not produce a resolution block, got: %s", got)
	}
}

func TestInstallHint_KnownCommands(t *testing.T) {
	cases := map[string]string{
		"npx":    "node",
		"uvx":    "uv",
		"python": "Python",
		"docker": "Docker",
		"madeup": "madeup",
	}
	for in, want := range cases {
		got := installHint(in)
		if !strings.Contains(strings.ToLower(got), strings.ToLower(want)) {
			t.Errorf("installHint(%q) → %q, expected to mention %q", in, got, want)
		}
	}
}

// docs.github.com/en/copilot/reference/hooks-reference carries
// `SubagentStart` zero times. The camelCase row exists
// ("subagentStart | A subagent is spawned (before it runs).") but has
// no PascalCase pairing under "Hook event input payloads", unlike the
// ten events that do. The adapter already knew that; this table did
// not, so `validate` vouched for a key Copilot parses and never fires
// (#888).
func TestValidate_FlagsCopilotSubagentStartPascalCase(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - copilot\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "spawn.yaml"),
		"name: spawn\nevent: SubagentStart\ncommand: \"echo hi\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err == nil {
		t.Error("validate vouched for an event the vendor documents nowhere")
	}
	if got := out.String(); !strings.Contains(got, "SubagentStart") {
		t.Errorf("expected the offending event echoed, got: %s", got)
	}
}

// The camelCase spelling is the documented one and still validates.
func TestValidate_AcceptsCopilotSubagentStartCamelCase(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - copilot\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "spawn.yaml"),
		"name: spawn\nevent: subagentStart\ncommand: \"echo hi\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	_ = root.Execute()
	if got := out.String(); strings.Contains(got, "unknown hook event") {
		t.Errorf("subagentStart is documented and must validate, got: %s", got)
	}
}

// validateKiroHookEvent writes a one-hook kiro project, runs `validate`
// in it, and returns the command output. Shared by the two #907 tests,
// which differ only in the event name and the expectation.
func validateKiroHookEvent(t *testing.T, event string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\ntargets:\n  - kiro\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "h.yaml"),
		"name: h\nevent: "+event+"\ncommand: \"echo hi\"\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	// validate exits non-zero once it reports an issue (#617), so the
	// error is not checked here; callers assert on the output instead.
	_ = root.Execute()
	return out.String()
}

// TestValidate_PointsKiroAgentSpawnAtSessionStart covers #907 and #1580.
//
// #660 accepted `AgentSpawn` when kiro.dev documented it. Kiro CLI 3.0
// made `SessionStart` the trigger, so #907 flagged `AgentSpawn` as
// unknown. Kiro's hook types page now says V3 "accepts `AgentSpawn` and
// `agentSpawn` for compatibility". validate still flags both, so specs
// stay on the canonical name, but names `SessionStart` instead of
// calling them unknown.
func TestValidate_PointsKiroAgentSpawnAtSessionStart(t *testing.T) {
	for _, event := range []string{"AgentSpawn", "agentSpawn"} {
		got := validateKiroHookEvent(t, event)
		if strings.Contains(got, "unknown hook event") {
			t.Errorf("%s is a documented kiro alias, not unknown: %s", event, got)
		}
		want := `hook event "` + event + `" is a kiro alias of "SessionStart"; use "SessionStart"`
		if !strings.Contains(got, want) {
			t.Errorf("validate must point %s at SessionStart, want %q in: %s", event, want, got)
		}
	}
}

// TestValidate_AcceptsKiroManualTrigger covers the other half of #907.
// `Manual` is a current v1 trigger on Kiro's CLI page, listed both in
// the trigger table ("User-triggered on demand") and in the matcher
// table. The "Legacy manual Hook" wording on /docs/hooks/types/ is
// about IDE 0.x hooks in the Agent Hooks panel, a different surface
// from the v1 JSON file schema this adapter writes.
func TestValidate_AcceptsKiroManualTrigger(t *testing.T) {
	if got := validateKiroHookEvent(t, "Manual"); strings.Contains(got, "unknown hook event") {
		t.Errorf("validate rejected the documented Manual trigger: %s", got)
	}
}

// Kiro CLI 2.25 added `SessionEnd` for V3 sessions (#1576).
func TestValidate_AcceptsKiroSessionEndTrigger(t *testing.T) {
	if got := validateKiroHookEvent(t, "SessionEnd"); strings.Contains(got, "unknown hook event") {
		t.Errorf("validate rejected the documented SessionEnd trigger: %s", got)
	}
}

// Kiro CLI 3.1.0 added the `PreCompact` and `PostCompact` triggers (#3136).
func TestValidate_AcceptsKiroCompactionTriggers(t *testing.T) {
	for _, event := range []string{"PreCompact", "PostCompact"} {
		if got := validateKiroHookEvent(t, event); strings.Contains(got, "unknown hook event") {
			t.Errorf("validate rejected the documented %s trigger: %s", event, got)
		}
	}
}

func TestValidate_AcceptsKiroPermissionRequest(t *testing.T) {
	if got := validateKiroHookEvent(t, "PermissionRequest"); strings.Contains(got, "unknown hook event") {
		t.Errorf("validate rejected PermissionRequest: %s", got)
	}
}

func TestValidate_PointsKiroPermissionRequestAliasAtCanonicalEvent(t *testing.T) {
	got := validateKiroHookEvent(t, "permissionRequest")
	if strings.Contains(got, "unknown hook event") || !strings.Contains(got, `kiro alias of "PermissionRequest"`) {
		t.Errorf("expected canonical event advice for permissionRequest: %s", got)
	}
}

func TestValidate_IgnoreSpecNoTargetReadsIsANote(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "ignore", "secrets.md"), "---\nname: secrets\n---\n.env\n")
	testutil.Chdir(t, dir)

	root := NewRootCmd("test")
	root.SetArgs([]string{"validate"})
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(errOut)
	if err := root.Execute(); err != nil {
		t.Errorf("validate failed on an ignore spec lint and sync accept: %v\n%s", err, out)
	}
	if !strings.HasPrefix(errOut.String(), "note: LINT004 "+filepath.FromSlash(".agnostic-ai/ignore/secrets.md")+": ignore spec not consumed by any enabled target; targets that support ignores: ") {
		t.Errorf("want a note naming the ignore spec, got stderr:\n%s", errOut)
	}
}
