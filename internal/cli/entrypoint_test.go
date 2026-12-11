package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A hand-authored entry-point file (no agnostic-ai provenance marker)
// must trigger a one-line warning before sync overwrites it so the
// user knows their content is about to be replaced.
func TestWriteAgnosticEntryPoints_WarnsBeforeOverwritingHandAuthored(t *testing.T) {
	dir := testutil.TempCwd(t)

	// Pre-existing root CLAUDE.md without provenance header.
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("# My Hand-Written CLAUDE.md\n\nKeep me.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAgnosticFile(t, "# Pointer body\n")

	var buf bytes.Buffer
	prev := logOut
	logOut = &buf
	defer func() { logOut = prev }()

	cfg := &config.Config{Targets: []string{"claude"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "CLAUDE.md appears hand-authored") {
		t.Errorf("expected hand-authored warning, got:\n%s", buf.String())
	}
}

// A subsequent sync with a generated header on disk must NOT trigger
// the warning — the file is already managed.
func TestWriteAgnosticEntryPoints_NoWarnWhenGeneratedHeaderPresent(t *testing.T) {
	dir := testutil.TempCwd(t)
	managed := header.With("# Pointer body\n", header.FormatMarkdown)
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(managed), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAgnosticFile(t, "# Pointer body\n")

	var buf bytes.Buffer
	prev := logOut
	logOut = &buf
	defer func() { logOut = prev }()

	cfg := &config.Config{Targets: []string{"claude"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "appears hand-authored") {
		t.Errorf("expected no warning on already-managed file, got:\n%s", buf.String())
	}
}

func TestResolveAgnosticBody_SeedsEditableTemplateWhenAbsent(t *testing.T) {
	testutil.TempCwd(t)

	body, err := resolveAgnosticBody(adapters.NewSession(adapters.DiscardNotes), false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(adapters.AgnosticEntryPointPath)
	if err != nil {
		t.Fatalf("AGNOSTIC_AI.md not created: %v", err)
	}
	if header.Has(string(data)) {
		t.Errorf("AGNOSTIC_AI.md is the source to edit and must not say do not edit:\n%s", data)
	}
	if string(data) != body {
		t.Errorf("AGNOSTIC_AI.md = %q, want the returned body %q", data, body)
	}
	if !strings.Contains(body, "generated from `.agnostic-ai/`") || !strings.Contains(body, "<!--") {
		t.Errorf("template should say the tool files are generated and leave a placeholder:\n%s", body)
	}
	if strings.Contains(body, "Where the specs live") || strings.Count(strings.TrimSpace(body), "\n") > 4 {
		t.Errorf("template should stay short; the long explanation lives in the docs:\n%s", body)
	}
}

func TestWriteAgnosticEntryPoints_SeededTemplateKeepsRootFilesGenerated(t *testing.T) {
	dir := testutil.TempCwd(t)
	cfg := &config.Config{Targets: []string{"claude"}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	claude, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !header.Has(string(claude)) {
		t.Errorf("CLAUDE.md is overwritten on sync and must keep the provenance header:\n%s", claude)
	}
	if !strings.Contains(string(claude), adapters.EntryPointBody()) {
		t.Errorf("CLAUDE.md should carry the seeded body:\n%s", claude)
	}
}

func TestWriteAgnosticEntryPoints_LeavesOldDefaultBodyAlone(t *testing.T) {
	dir := testutil.TempCwd(t)
	old := header.With(legacyDefaultBody, header.FormatMarkdown)
	writeAgnosticFile(t, old)
	cfg := &config.Config{Targets: []string{"claude"}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(adapters.AgnosticEntryPointPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != old {
		t.Errorf("sync must not rewrite an existing AGNOSTIC_AI.md:\n%s", got)
	}
	claude, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(claude), header.Marker) != 1 || !strings.Contains(string(claude), "## Where the specs live") {
		t.Errorf("CLAUDE.md should carry the old body under one header:\n%s", claude)
	}
}

func TestResolveAgnosticBody_UsesExistingContent(t *testing.T) {
	testutil.TempCwd(t)
	custom := "# My Project\n\nCustom instructions here.\n"
	writeAgnosticFile(t, custom)

	body, err := resolveAgnosticBody(adapters.NewSession(adapters.DiscardNotes), false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body != custom {
		t.Errorf("body = %q, want %q", body, custom)
	}
}

func TestResolveAgnosticBody_StripsHeaderFromExisting(t *testing.T) {
	testutil.TempCwd(t)
	rawBody := "# My Project\n\nInstructions.\n"
	writeAgnosticFile(t, header.With(rawBody, header.FormatMarkdown))

	body, err := resolveAgnosticBody(adapters.NewSession(adapters.DiscardNotes), false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if header.Has(body) {
		t.Errorf("returned body still contains header: %q", body)
	}
	if body != rawBody {
		t.Errorf("body = %q, want %q", body, rawBody)
	}
}

func TestWriteAgnosticEntryPoints_DistributesBodyToTargets(t *testing.T) {
	dir := testutil.TempCwd(t)
	custom := "# Project\n\nMy instructions.\n"
	writeAgnosticFile(t, custom)
	cfg := &config.Config{Targets: []string{"claude", "codex"}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, []string{"claude", "codex"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(agents), custom) {
		t.Errorf("AGENTS.md missing custom body (%v):\n%s", err, agents)
	}
	// Codex writes the body into AGENTS.md, so CLAUDE.md imports it rather
	// than carrying a second copy Cursor would also load.
	claude, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil || !strings.Contains(string(claude), "\n@AGENTS.md\n") || strings.Contains(string(claude), "My instructions.") {
		t.Errorf("CLAUDE.md should import AGENTS.md (%v):\n%s", err, claude)
	}
}

// A run limited to claude writes the CLAUDE.md a full run writes, so
// `sync -t claude` and `sync --check -t claude` agree with a plain sync.
func TestWriteAgnosticEntryPoints_ClaudeOnlyRunStillImportsAgents(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nMy instructions.\n")
	cfg := &config.Config{Targets: []string{"claude", "codex"}}
	claudeBody := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(header.Strip(string(data)))
	}

	// With no AGENTS.md on disk, an import would leave Claude nothing.
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if got := claudeBody(); !strings.Contains(got, "My instructions.") {
		t.Errorf("CLAUDE.md without AGENTS.md = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("a claude-only run wrote AGENTS.md, err=%v", err)
	}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if got := claudeBody(); got != "@AGENTS.md" {
		t.Errorf("CLAUDE.md with a current AGENTS.md = %q", got)
	}

	// A stale AGENTS.md would hide the new text from Claude.
	writeAgnosticFile(t, "# Project\n\nNew instructions.\n")
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if got := claudeBody(); !strings.Contains(got, "New instructions.") {
		t.Errorf("CLAUDE.md with a stale AGENTS.md = %q", got)
	}
}

func TestSyncCheck_TargetFilterMatchesFullSync(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A rule inlined into AGENTS.md keeps a full CLAUDE.md, so drop it.
	if err := os.Remove(filepath.Join(dir, ".agnostic-ai", "rules", "r1.md")); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) error {
		root := NewRootCmd("test")
		root.SetArgs(args)
		return root.Execute()
	}
	for _, args := range [][]string{{"sync"}, {"sync", "--check", "-t", "claude"}, {"sync", "--check", "--only", "claude"}, {"sync", "-t", "claude"}, {"sync", "--check"}} {
		if err := run(args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}

	if err := os.WriteFile(adapters.AgnosticEntryPointPath, []byte("Run tests.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run("sync", "--check", "-t", "claude"); err == nil {
		t.Error("sync --check -t claude passed with an edited AGNOSTIC_AI.md")
	}
}

// A user-owned AGENTS.md is never written, so a claude run decides the
// import the way a full run does, without comparing it.
func TestSyncCheck_TargetFilterMatchesFullSyncWithUnmanagedAgents(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := os.WriteFile(filepath.Join(dir, "agnostic-ai.yaml"), []byte("version: 1\ntargets: [claude, codex]\nsync:\n  unmanaged: [AGENTS.md]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, ".agnostic-ai", "rules", "r1.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("My own notes.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"sync"}, {"sync", "--check", "-t", "claude"}} {
		root := NewRootCmd("test")
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

// Claude Code-only text stays in CLAUDE.md after the import line, while
// AGENTS.md keeps only what its readers share.
func TestWriteAgnosticEntryPoints_ClaudeImportsAgentsAndKeepsItsOwnBlock(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nShared.\n\n::target claude\nClaude only.\n::end\n")
	cfg := &config.Config{Targets: []string{"claude", "codex"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	claude, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if got := header.Strip(string(claude)); strings.TrimSpace(got) != "@AGENTS.md\n\nClaude only." {
		t.Errorf("CLAUDE.md = %q", got)
	}
	agents, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if !strings.Contains(string(agents), "Shared.") || strings.Contains(string(agents), "Claude only.") {
		t.Errorf("AGENTS.md = %q", agents)
	}
}

// A body that shows another tool text Claude Code does not read cannot be
// imported, so CLAUDE.md keeps its own full copy.
func TestWriteAgnosticEntryPoints_KeepsAFullCopyWhenTheViewsDiffer(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "Shared.\n\n::target codex\nCodex only.\n::end\n")
	cfg := &config.Config{Targets: []string{"claude", "codex"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatal(err)
	}
	claude, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if strings.Contains(string(claude), "@AGENTS.md") || !strings.Contains(string(claude), "Shared.") {
		t.Errorf("CLAUDE.md = %q", claude)
	}
}

func TestWriteAgnosticEntryPoints_AgnosticFileNotOverwrittenWhenExists(t *testing.T) {
	testutil.TempCwd(t)
	custom := "# My instructions\n"
	writeAgnosticFile(t, custom)

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), &config.Config{}, spec.Bundle{}, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(adapters.AgnosticEntryPointPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != custom {
		t.Errorf("AGNOSTIC_AI.md was overwritten; got:\n%s", data)
	}
}

func TestWriteAgnosticEntryPoints_ImportModeWiresRulesIntoClaude(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nMy instructions.\n")
	cfg := &config.Config{
		Targets: []string{"claude"},
		Outputs: map[string]config.Output{"claude": {RulesMode: "import"}},
	}
	b := spec.Bundle{Rules: []spec.Entry{
		{Kind: spec.KindRule, Name: "style", Path: "rules/style.md", Body: "style body"},
	}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, b, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{adapters.RulesStartMarker, "@.claude/rules/style.md", "My instructions."} {
		if !strings.Contains(got, want) {
			t.Errorf("CLAUDE.md missing %q:\n%s", want, got)
		}
	}
	// Import mode keeps the pointer body; it must not inline rule bodies.
	if strings.Contains(got, "style body") {
		t.Errorf("import mode must not inline rule bodies:\n%s", got)
	}
}

func TestWriteAgnosticEntryPoints_DefaultClaudeOmitsRulesBlock(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nMy instructions.\n")
	cfg := &config.Config{Targets: []string{"claude"}}
	b := spec.Bundle{Rules: []spec.Entry{
		{Kind: spec.KindRule, Name: "style", Path: "rules/style.md", Body: "style body"},
	}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, b, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), adapters.RulesStartMarker) {
		t.Errorf("default claude must not wire rules into CLAUDE.md:\n%s", data)
	}
}

func TestWriteAgnosticEntryPoints_StripImportsForNonResolvingTargets(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nGuidance.\n\n@docs/architecture.md\n")
	cfg := &config.Config{
		Targets: []string{"claude", "codex"},
		Sync:    config.SyncConfig{ResolveImports: "strip"},
	}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	claudeBody := readFile(t, filepath.Join(dir, "CLAUDE.md"))
	if !strings.Contains(claudeBody, "@docs/architecture.md") {
		t.Errorf("claude resolves imports; CLAUDE.md must keep the @-line:\n%s", claudeBody)
	}
	codexBody := readFile(t, filepath.Join(dir, "AGENTS.md"))
	if strings.Contains(codexBody, "@docs/architecture.md") {
		t.Errorf("codex cannot resolve imports; AGENTS.md should drop the @-line:\n%s", codexBody)
	}
}

func TestWriteAgnosticEntryPoints_InlineImportsForNonResolvingTargets(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "architecture.md"), []byte("Layered design.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAgnosticFile(t, "# Project\n\n@docs/architecture.md\n")
	cfg := &config.Config{
		Targets: []string{"claude", "codex"},
		Sync:    config.SyncConfig{ResolveImports: "inline"},
	}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if claudeBody := readFile(t, filepath.Join(dir, "CLAUDE.md")); !strings.Contains(claudeBody, "@docs/architecture.md") {
		t.Errorf("CLAUDE.md must keep the @-line for native resolution:\n%s", claudeBody)
	}
	codexBody := readFile(t, filepath.Join(dir, "AGENTS.md"))
	if !strings.Contains(codexBody, "Layered design.") {
		t.Errorf("AGENTS.md should inline the referenced content:\n%s", codexBody)
	}
}

func TestWriteAgnosticEntryPoints_DefaultPassesImportsThrough(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\n@docs/architecture.md\n")
	cfg := &config.Config{Targets: []string{"codex"}}

	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, spec.Bundle{}, cfg.Targets); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body := readFile(t, filepath.Join(dir, "AGENTS.md")); !strings.Contains(body, "@docs/architecture.md") {
		t.Errorf("default mode must pass @-lines through verbatim:\n%s", body)
	}
}

func writeAgnosticFile(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(".agnostic-ai", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(adapters.AgnosticEntryPointPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Codex and Cline join the shared AGENTS.md group: one deduplicated
// write carries the pointer body, and the rules block the inline
// consumers (codex among them) need is present. Cline alone does not
// force the inline block since .clinerules/ delivers its rules
// natively.
func TestWriteAgnosticEntryPoints_CodexAndClineShareAGENTSMd(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nMy instructions.\n")
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Body: "rule body"},
	})

	cfg := &config.Config{Targets: []string{"codex", "cline"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, b, []string{"codex", "cline"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md not written: %v", err)
	}
	if !strings.Contains(string(data), "My instructions.") {
		t.Errorf("AGENTS.md missing pointer body:\n%s", data)
	}
	if !strings.Contains(string(data), "rule body") {
		t.Errorf("codex inlines rules, so the shared AGENTS.md must carry them:\n%s", data)
	}
}

// Zed reads the first matching instruction file, and copilot's
// entry-point outranks AGENTS.md there. Zed's own file is `.rules`,
// rank 1, so the rule bodies reach it whatever else is enabled (#624).
func TestWriteAgnosticEntryPoints_ZedRulesOutrankCopilotInstructions(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nMy instructions.\n")
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Body: "rule body"},
	})

	cfg := &config.Config{Targets: []string{"zed", "copilot"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, b, []string{"zed", "copilot"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".rules"))
	if err != nil {
		t.Fatalf(".rules not written: %v", err)
	}
	if !strings.Contains(string(data), "My instructions.") {
		t.Errorf(".rules missing pointer body:\n%s", data)
	}
	if !strings.Contains(string(data), "rule body") {
		t.Errorf("zed inlines rules, so .rules must carry them:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("zed no longer consumes AGENTS.md; want it unwritten, stat err: %v", err)
	}
}

func TestWriteAgnosticEntryPoints_ClineAloneNoInlineRules(t *testing.T) {
	dir := testutil.TempCwd(t)
	writeAgnosticFile(t, "# Project\n\nMy instructions.\n")
	b := spec.NewBundle([]spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Body: "rule body"},
	})

	cfg := &config.Config{Targets: []string{"cline"}}
	if err := writeAgnosticEntryPoints(adapters.NewSession(adapters.DiscardNotes), cfg, b, []string{"cline"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md not written: %v", err)
	}
	if strings.Contains(string(data), "rule body") {
		t.Errorf("cline delivers rules via .clinerules/; AGENTS.md must stay a slim pointer:\n%s", data)
	}
}
