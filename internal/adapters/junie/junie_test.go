package junie

import (
	"encoding/json"
	"errors"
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

// TestEmit_WritesRulesInlineAndAgentsNatively confirms rule bodies
// inline into .junie/AGENTS.md, the only file Junie's strict-precedence
// guidelines lookup ever opens in a synced project (#552), rather than
// landing in the pre-fix `.junie/rules/` directory, which nothing
// reads, while agent bodies land at their own native
// `.junie/agents/<name>.md` file (#604) instead of inlining alongside
// the rules.
func TestEmit_WritesRulesInlineAndAgentsNatively(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Body: "rule body"},
		{Kind: spec.KindAgent, Name: "ag1", Body: "agent body"},
		{Kind: spec.KindSkill, Name: "sk1", Body: "skill"},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/skills/sk1/SKILL.md")); err != nil {
		t.Errorf("missing .junie/skills/sk1/SKILL.md")
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/rules")); !os.IsNotExist(err) {
		t.Errorf("expected no .junie/rules directory, err=%v", err)
	}

	entryBody := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	for _, want := range []string{"### r1", "rule body"} {
		if !strings.Contains(entryBody, want) {
			t.Errorf(".junie/AGENTS.md missing %q:\n%s", want, entryBody)
		}
	}
	if strings.Contains(entryBody, "agent body") {
		t.Errorf(".junie/AGENTS.md must not inline the agent body once a native destination exists:\n%s", entryBody)
	}

	agentFile := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/agents/ag1.md"))
	if !strings.Contains(agentFile, "agent body") {
		t.Errorf(".junie/agents/ag1.md missing the agent body:\n%s", agentFile)
	}
}

// Native Agent Skills shipped for Junie 2026-07-31 (target-audit
// 2026-08-01): "Project scope: `<projectRoot>/.junie/skills/<skill-name>/`"
// and "The `SKILL.md` file is required. A folder without it is not
// recognized as a skill." The pre-fix flat form
// (`.junie/rules/skill-<name>.md`) never reaches that path and drops
// any bundled asset sitting next to the skill's source SKILL.md.
func TestEmit_Skill_WritesFolderNotFlatFile(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindSkill, Name: "reviewer-kit", Meta: map[string]any{"description": "Review helpers."}, Body: "Use these helpers."},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/skills/reviewer-kit/SKILL.md"))
	for _, want := range []string{"name: reviewer-kit", "description: Review helpers.", "Use these helpers."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/rules/skill-reviewer-kit.md")); !os.IsNotExist(err) {
		t.Errorf("expected no flat .junie/rules/skill-reviewer-kit.md, err=%v", err)
	}
}

func TestEmit_SkillNameLimit(t *testing.T) {
	dir := testutil.TempCwd(t)
	valid := strings.Repeat("a", 64)
	skill := spec.Entry{Kind: spec.KindSkill, Name: valid, Path: "specs/skills/accepted/SKILL.md", Body: "Check code."}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{skill}), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie", "skills", valid, "SKILL.md")); err != nil {
		t.Errorf("64-character skill was not written: %v", err)
	}
	skill.Name += "a"
	skill.Path = "specs/skills/refused/SKILL.md"
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle([]spec.Entry{skill}), &config.Config{}, false)
	if err == nil || !strings.Contains(err.Error(), "64 characters") || !strings.Contains(err.Error(), skill.Path) {
		t.Errorf("expected a Junie size error naming the source, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie", "skills", skill.Name, "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("65-character skill was written: %v", err)
	}
}

// TestEmit_SkillsDirOverride_WritesToCustomDir confirms
// outputs.junie.skills-dir redirects the folder-per-skill output,
// consistent with every other emit.OutputSkillsDir consumer.
func TestEmit_SkillsDirOverride_WritesToCustomDir(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{"junie": {SkillsDir: "custom/skills"}},
	}
	entries := []spec.Entry{{Kind: spec.KindSkill, Name: "sk1", Body: "skill body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "custom/skills/sk1/SKILL.md")); err != nil {
		t.Errorf("expected custom/skills/sk1/SKILL.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/skills/sk1/SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("expected no output at the default skills dir once overridden, err=%v", err)
	}
}

// TestEmit_RulesDirOverride_SweepsStaleGeneratedFiles covers a project
// that customized outputs.junie.rules-dir under the pre-#552 adapter:
// this adapter no longer writes rule/agent files to any rules-dir (see
// the package doc), but the override still resolves the sweep target so
// a stale agnostic-ai-managed copy is cleaned up wherever the user had
// it pointed, exactly like RemoveGeneratedTree's other callers.
func TestEmit_RulesDirOverride_SweepsStaleGeneratedFiles(t *testing.T) {
	dir := testutil.TempCwd(t)

	stale := filepath.Join(dir, "custom/junie-rules/r1.md")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	staleContent := "<!-- Generated by agnostic-ai. Do not edit this file directly; edit specs under .agnostic-ai/ and run `agnostic-ai sync`. -->\n\n# r1\n\nold rule body\n"
	if err := os.WriteFile(stale, []byte(staleContent), 0o644); err != nil {
		t.Fatal(err)
	}
	handAuthored := filepath.Join(dir, "custom/junie-rules/notes.md")
	if err := os.WriteFile(handAuthored, []byte("# hand-authored notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Outputs: map[string]config.Output{"junie": {RulesDir: "custom/junie-rules"}},
	}
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Body: "rule body"},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("expected the stale agnostic-ai-managed file to be swept, err=%v", err)
	}
	if _, err := os.Stat(handAuthored); err != nil {
		t.Errorf("expected the hand-authored file to survive the sweep: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/rules")); !os.IsNotExist(err) {
		t.Errorf("expected no output at the default .junie/rules once overridden, err=%v", err)
	}

	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	if !strings.Contains(got, "rule body") {
		t.Errorf(".junie/AGENTS.md missing the rule body:\n%s", got)
	}
}

func TestEmit_MCPFileWritten(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "server"},
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".junie/mcp/mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(got)
	if !strings.Contains(body, `"mcpServers"`) {
		t.Errorf("expected mcpServers key: %s", body)
	}
	if !strings.Contains(body, `"fs"`) {
		t.Errorf("expected fs server entry: %s", body)
	}
}

func TestEmit_NoMCPFileWhenNoEntries(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{{Kind: spec.KindRule, Name: "r1", Body: "rule"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/mcp/mcp.json")); !os.IsNotExist(err) {
		t.Errorf("expected no mcp.json when bundle has no MCP entries, err=%v", err)
	}
}

func TestEmit_NoRootAGENTSMd_ByDefault(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{{Kind: spec.KindAgent, Name: "ag1", Body: "agent"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Errorf("adapter must not write the root AGENTS.md; sync owns that file, err=%v", err)
	}
}

// Junie's own lookup order always checks `.junie/AGENTS.md` first
// (target-audit 2026-08-08: junie.jetbrains.com/docs/junie-ide-plugin.html
// lists it as "the most preferred standard location", and #552 confirmed
// that lookup is strict precedence, not a merge, so this is the only
// file Junie ever opens in a synced project). This adapter writes the
// pointer body there unconditionally; a bare pointer with no rule
// content would leave Junie with nothing (#552's core bug), since there
// is no other surface for a rule to fall back to.
func TestEmit_WritesJunieAGENTSMd(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{{Kind: spec.KindRule, Name: "r1", Body: "rule body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	if !strings.Contains(got, "Generated by agnostic-ai") {
		t.Errorf(".junie/AGENTS.md missing provenance header:\n%s", got)
	}
	if !strings.Contains(got, "# Project instructions") {
		t.Errorf(".junie/AGENTS.md missing the canonical pointer body:\n%s", got)
	}
	if !strings.Contains(got, "### r1") || !strings.Contains(got, "rule body") {
		t.Errorf(".junie/AGENTS.md missing the inlined rule body:\n%s", got)
	}
	if n := strings.Count(got, "Generated by agnostic-ai"); n != 1 {
		t.Errorf("expected exactly one provenance header in .junie/AGENTS.md, found %d:\n%s", n, got)
	}
}

// A hand-edited .agnostic-ai/AGNOSTIC_AI.md drives every entry-point
// file, not just the root one: .junie/AGENTS.md must mirror the same
// custom body, header stripped and re-applied exactly once.
func TestEmit_JunieAGENTSMd_MirrorsHandEditedAgnosticFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	custom := "<!-- Generated by agnostic-ai. Do not edit this file directly; edit specs under .agnostic-ai/ and run `agnostic-ai sync`. -->\n\n# Custom conventions\n\nHand-edited pointer body.\n"
	if err := os.MkdirAll(filepath.Join(dir, ".agnostic-ai"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	entries := []spec.Entry{{Kind: spec.KindRule, Name: "r1", Body: "rule body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	if !strings.Contains(got, "# Custom conventions") || !strings.Contains(got, "Hand-edited pointer body.") {
		t.Errorf(".junie/AGENTS.md must mirror the hand-edited AGNOSTIC_AI.md body, got:\n%s", got)
	}
	if !strings.Contains(got, "### r1") || !strings.Contains(got, "rule body") {
		t.Errorf(".junie/AGENTS.md must still inline the rule body on top of the hand-edited pointer, got:\n%s", got)
	}
	if n := strings.Count(got, "Generated by agnostic-ai"); n != 1 {
		t.Errorf("expected exactly one provenance header (no header stacking), found %d:\n%s", n, got)
	}
	if strings.Contains(got, "# Project instructions") {
		t.Errorf("expected the hand-edited body, not the generated template, got:\n%s", got)
	}
}

// A fenced AGNOSTIC_AI.md must be filtered for junie before it lands in
// .junie/AGENTS.md, the same as every other entry-point file: marker
// lines never reach the output, and a paragraph fenced for a different
// target never leaks in.
func TestEmit_JunieAGENTSMd_FiltersFences(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	source := "Shared line.\n\n::target junie\nJunie-only line.\n::end\n\n::target claude\nClaude-only line.\n::end\n"
	if err := os.MkdirAll(filepath.Join(dir, ".agnostic-ai"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(nil), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	if !strings.Contains(got, "Shared line.") || !strings.Contains(got, "Junie-only line.") {
		t.Errorf(".junie/AGENTS.md missing its own content:\n%s", got)
	}
	if strings.Contains(got, "Claude-only line.") {
		t.Errorf(".junie/AGENTS.md leaked a paragraph fenced for a different target:\n%s", got)
	}
	if strings.Contains(got, "::target") || strings.Contains(got, "::end") {
		t.Errorf(".junie/AGENTS.md leaked a fence marker line:\n%s", got)
	}
}

// TestEmit_StaleAgentsAppendix_DroppedOnNextSync covers a project last
// synced by the pre-#604 adapter: `.junie/AGENTS.md` on disk still
// carries the old sentinel-marked `## Agents` block. `.junie/AGENTS.md`
// is fully regenerated from the canonical pointer body on every sync
// rather than patched in place, so the stale block disappears on the
// very next run with no dedicated sweep step, the same way any other
// stale content in that file would.
func TestEmit_StaleAgentsAppendix_DroppedOnNextSync(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	stale := "<!-- Generated by agnostic-ai. Do not edit this file directly; edit specs under .agnostic-ai/ and run `agnostic-ai sync`. -->\n\n# AI Project Conventions\n\n<!-- agnostic-ai:agents:start -->\n\n## Agents\n\n### ag1\n\n<!-- source: agents/ag1.md -->\nold agent body\n\n<!-- agnostic-ai:agents:end -->\n"
	if err := os.MkdirAll(filepath.Join(dir, ".junie"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".junie", "AGENTS.md"), []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}

	entries := []spec.Entry{{Kind: spec.KindAgent, Name: "ag1", Body: "new agent body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	if strings.Contains(got, "## Agents") || strings.Contains(got, "old agent body") || strings.Contains(got, "agnostic-ai:agents:start") {
		t.Errorf("expected the stale ## Agents block swept on re-sync, got:\n%s", got)
	}

	agentFile := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/agents/ag1.md"))
	if !strings.Contains(agentFile, "new agent body") {
		t.Errorf(".junie/agents/ag1.md missing the current agent body:\n%s", agentFile)
	}
}

// TestEmit_WritesNativeAgentFile confirms an agent spec lands at its
// native `.junie/agents/<name>.md` file with vendor-documented
// frontmatter fields passed through verbatim (#604): the file format
// needs no translation, since agnostic-ai's own field names already
// match junie.jetbrains.com/docs/junie-cli-subagents.html's example.
func TestEmit_WritesNativeAgentFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{
		{
			Kind: spec.KindAgent,
			Name: "code-review-helper",
			Meta: map[string]any{
				"description":         "Review a change and propose a safe patch",
				"tools":               []any{"Read", "Grep", "Edit"},
				"disallowedTools":     []any{"Bash", "WebSearch"},
				"mcpServers":          []any{"github"},
				"model":               "sonnet",
				"reasoningLevel":      "high",
				"maxTurns":            20,
				"skills":              []any{"kotlin", "writerside"},
				"allowPromptArgument": true,
			},
			MetaKeys: []string{"description", "tools", "disallowedTools", "mcpServers", "model", "reasoningLevel", "maxTurns", "skills", "allowPromptArgument"},
			Body:     "You are a careful code reviewer.",
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/agents/code-review-helper.md"))
	for _, want := range []string{
		"Generated by agnostic-ai",
		"description: Review a change and propose a safe patch",
		"tools:\n  - Read\n  - Grep\n  - Edit",
		"disallowedTools:\n  - Bash\n  - WebSearch",
		"mcpServers:\n  - github",
		"model: sonnet",
		"reasoningLevel: high",
		"maxTurns: 20",
		"skills:\n  - kotlin\n  - writerside",
		"allowPromptArgument: true",
		"You are a careful code reviewer.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf(".junie/agents/code-review-helper.md missing %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	entryBody := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/AGENTS.md"))
	if strings.Contains(entryBody, "careful code reviewer") {
		t.Errorf(".junie/AGENTS.md must not also carry the agent body:\n%s", entryBody)
	}
}

// TestEmit_AgentsDirOverride_WritesToCustomDir confirms
// outputs.junie.agents-dir redirects the per-agent output, including
// to the shared `.agents/` tree the vendor also documents scanning.
func TestEmit_AgentsDirOverride_WritesToCustomDir(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{"junie": {AgentsDir: ".agents"}},
	}
	entries := []spec.Entry{{Kind: spec.KindAgent, Name: "ag1", Body: "agent body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agents/ag1.md")); err != nil {
		t.Errorf("expected .agents/ag1.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/agents/ag1.md")); !os.IsNotExist(err) {
		t.Errorf("expected no output at the default agents dir once overridden, err=%v", err)
	}
}

// TestEmit_WritesNativeCommandFile confirms a command spec lands at
// its native `.junie/commands/<name>.md` file (#605). The vendor
// documents `description` as the only frontmatter field, but any other
// key still passes through the same way emitAgents does.
func TestEmit_WritesNativeCommandFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{
		{
			Kind:     spec.KindCommand,
			Name:     "explain",
			Meta:     map[string]any{"description": "Explain the code in $file"},
			MetaKeys: []string{"description"},
			Body:     "Explain the code in $file and suggest improvements.",
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".junie/commands/explain.md"))
	for _, want := range []string{
		"Generated by agnostic-ai",
		"description: Explain the code in $file",
		"Explain the code in $file and suggest improvements.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf(".junie/commands/explain.md missing %q:\n%s", want, got)
		}
	}
}

// TestEmit_CommandsDirOverride_WritesToCustomDir confirms
// outputs.junie.commands-dir redirects the per-command output.
func TestEmit_CommandsDirOverride_WritesToCustomDir(t *testing.T) {
	dir := testutil.TempCwd(t)

	cfg := &config.Config{
		Outputs: map[string]config.Output{"junie": {CommandsDir: "custom/commands"}},
	}
	entries := []spec.Entry{{Kind: spec.KindCommand, Name: "cmd1", Body: "command body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "custom/commands/cmd1.md")); err != nil {
		t.Errorf("expected custom/commands/cmd1.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/commands/cmd1.md")); !os.IsNotExist(err) {
		t.Errorf("expected no output at the default commands dir once overridden, err=%v", err)
	}
}

// This adapter reads AGNOSTIC_AI.md when present but never creates it:
// that bootstrap stays sync's responsibility (internal/cli/entrypoint.go).
func TestEmit_DoesNotCreateAgnosticAIFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{{Kind: spec.KindAgent, Name: "ag1", Body: "agent"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md")); !os.IsNotExist(err) {
		t.Errorf("adapter must not create AGNOSTIC_AI.md itself; sync's central write owns that bootstrap, err=%v", err)
	}
}

// .aiignore is Junie's project ignore file, same syntax as .gitignore
// ("creating and configuring an `.aiignore` file in the project root
// directory", junie.jetbrains.com/docs/junie-ide-plugin.html).
func TestEmit_IgnoreFile_WritesAiignore(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{{Kind: spec.KindIgnore, Name: "secrets", Body: "*.env\nsecrets/"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".aiignore"))
	if err != nil {
		t.Fatalf("missing .aiignore: %v", err)
	}
	body := string(got)
	if !strings.Contains(body, "*.env") || !strings.Contains(body, "secrets/") {
		t.Errorf("missing ignore patterns, got:\n%s", body)
	}
	if !strings.HasPrefix(body, "#") {
		t.Errorf("expected shell-style (#) provenance header, got:\n%s", body)
	}
}

func TestEmit_IgnoreFileOverride(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	cfg := &config.Config{Outputs: map[string]config.Output{"junie": {IgnoreFile: ".junie/aiignore"}}}
	entries := []spec.Entry{{Kind: spec.KindIgnore, Name: "secrets", Body: "*.env"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), cfg, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie/aiignore")); err != nil {
		t.Errorf("expected override path written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".aiignore")); !os.IsNotExist(err) {
		t.Errorf("override must not also write the default, err=%v", err)
	}
}

// An empty bundle writes no ignore file at all: a stray empty
// `.aiignore` would read as "nothing is protected" while looking
// configured.
func TestEmit_IgnoreFile_SkippedWhenNoSpecs(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	entries := []spec.Entry{{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule body"}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".aiignore")); !os.IsNotExist(err) {
		t.Errorf("expected no .aiignore for a bundle with no ignore specs, err=%v", err)
	}
}

// Junie's subagent frontmatter table requires `[a-z0-9][a-z0-9_-]*` for
// `name`, and the filename fallback carries the same constraint. Emit
// fails rather than writing an agent file the documented rule rejects
// (#857).
func TestEmit_Agent_RejectsNameBreakingVendorRegex(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{{Kind: spec.KindAgent, Name: "_Deploy_Bot", Body: "body"}}
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false)
	if err == nil {
		t.Fatal("expected an error for an agent name breaking the vendor regex")
	}
	for _, want := range []string{"junie", "agent", "_Deploy_Bot"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error must name %q, got: %v", want, err)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".junie/agents/_Deploy_Bot.md")); !os.IsNotExist(statErr) {
		t.Errorf("invalid agent file must not be written, err=%v", statErr)
	}
}

// Junie's regex is looser than opencode's: underscores and digits are
// allowed, and the first character can be a lowercase letter or digit.
func TestEmit_Agent_AcceptsValidVendorNames(t *testing.T) {
	testutil.TempCwd(t)

	for _, name := range []string{"deploy", "deploy-bot", "deploy_bot", "d1_2-3", "7review", "0", "Deploy_Bot", "Deploy Bot", "Helper.agent"} {
		entries := []spec.Entry{{Kind: spec.KindAgent, Name: name, Body: "body"}}
		if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
			t.Errorf("valid agent name %q rejected: %v", name, err)
		}
		got := adaptertest.ReadFile(t, filepath.Join(".junie/agents", name+".md"))
		if !strings.Contains(got, "body") {
			t.Errorf("agent body absent for %s: %s", name, got)
		}
	}
}

func TestEmit_Agent_RefusesCollidingNativeNamesBeforeWriting(t *testing.T) {
	dir := testutil.TempCwd(t)
	agents := []spec.Entry{
		{Kind: spec.KindAgent, Name: "Ship It", Path: "agents/a.md"},
		{Kind: spec.KindAgent, Name: "reviewer", Path: "agents/b.md", Meta: map[string]any{"x-junie": map[string]any{"name": "ship-it"}}},
	}
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(agents), &config.Config{}, false)
	if err == nil || !strings.Contains(err.Error(), "ship-it") || !strings.Contains(err.Error(), "agents/a.md") || !strings.Contains(err.Error(), "agents/b.md") {
		t.Errorf("want both sources and their shared native name, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".junie")); !os.IsNotExist(err) {
		t.Errorf("collision must stop before any output, got %v", err)
	}
}

// The project-local AGNOSTIC_AI.md extends the shared one in every entry
// point sync writes, and .junie/AGENTS.md is written here, not centrally.
func TestEmit_EntryPointAppendsProjectLocalInstructions(t *testing.T) {
	dir := testutil.TempCwd(t)
	for path, content := range map[string]string{
		emit.AgnosticEntryPointPath:     "Shared line.\n",
		emit.ProjectLocalEntryPointPath: "Local line.\n\n::target claude\nClaude-only line.\n::end\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	entries := []spec.Entry{{Kind: spec.KindRule, Name: "r1", Body: "Rule line."}}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, defaultEntryFile))
	shared, rules, local := strings.Index(got, "Shared line."), strings.Index(got, emit.RulesEndMarker), strings.Index(got, "Local line.")
	if shared < 0 || rules < 0 || local < rules {
		t.Errorf("want shared text, rules, then local text:\n%s", got)
	}
	if strings.Contains(got, "Claude-only line.") {
		t.Errorf("a claude-only fence leaked into junie:\n%s", got)
	}
}

func TestEmit_EntryPointReportsInstructionReadErrors(t *testing.T) {
	requireReadError := func(t *testing.T, path string) {
		t.Helper()
		testutil.TempCwd(t)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(nil), &config.Config{}, false)
		pathErr, ok := errors.AsType[*os.PathError](err)
		// The adapter reports the path it read, joined with the OS separator,
		// so compare the slash forms: on Windows the PathError carries
		// `.agnostic-ai\AGNOSTIC_AI.md` while the constant stays slash-form.
		if !ok || filepath.ToSlash(pathErr.Path) != filepath.ToSlash(path) ||
			errors.Is(err, os.ErrNotExist) {
			t.Errorf("want a read error for %s, got %v", path, err)
		}
	}
	t.Run("shared", func(t *testing.T) {
		requireReadError(t, emit.AgnosticEntryPointPath)
	})
	t.Run("local", func(t *testing.T) {
		requireReadError(t, emit.ProjectLocalEntryPointPath)
	})
}

// writeFiles writes each path with its content, creating parent dirs.
func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Junie cannot follow `@path` lines, so sync.resolve-imports applies to
// .junie/AGENTS.md exactly as to the central entry points: in the shared
// body and in the project-local block alike.
func TestEmit_EntryPointAppliesResolveImports(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		wantText  bool
		wantToken bool
	}{
		{emit.ImportModeInline, true, false},
		{emit.ImportModeStrip, false, false},
		{emit.ImportModePassthrough, false, true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := testutil.TempCwd(t)
			writeFiles(t, map[string]string{
				emit.AgnosticEntryPointPath:        "Shared line.\n\n@docs/shared.md\n",
				emit.ProjectLocalEntryPointPath:    "Local line.\n\n@docs/local.md\n",
				filepath.Join("docs", "shared.md"): "Shared import text.\n",
				filepath.Join("docs", "local.md"):  "Local import text.\n",
			})

			cfg := &config.Config{Sync: config.SyncConfig{ResolveImports: tc.mode}}
			if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(nil), cfg, false); err != nil {
				t.Fatal(err)
			}
			got := adaptertest.ReadFile(t, filepath.Join(dir, defaultEntryFile))
			for _, name := range []string{"Shared", "Local"} {
				if strings.Contains(got, name+" import text.") != tc.wantText {
					t.Errorf("%s import: want inlined text %v:\n%s", name, tc.wantText, got)
				}
				if strings.Contains(got, "@docs/"+strings.ToLower(name)+".md") != tc.wantToken {
					t.Errorf("%s import: want literal @path %v:\n%s", name, tc.wantToken, got)
				}
			}
		})
	}
}

func TestEmit_EntryPointNamesTheLocalFileOnAMissingInlineImport(t *testing.T) {
	testutil.TempCwd(t)
	writeFiles(t, map[string]string{emit.ProjectLocalEntryPointPath: "@docs/missing.md\n"})

	cfg := &config.Config{Sync: config.SyncConfig{ResolveImports: emit.ImportModeInline}}
	err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(nil), cfg, false)
	if err == nil || !strings.Contains(err.Error(), emit.ProjectLocalEntryPointPath) || !strings.Contains(err.Error(), "docs/missing.md") {
		t.Errorf("want an error naming the local file and the missing import, got %v", err)
	}
}

func TestEmit_MCPTimeoutUsesJunieOverrideWithoutClaudeFields(t *testing.T) {
	testutil.TempCwd(t)
	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "stdio", Meta: map[string]any{"command": "server", "timeout": 900000, "alwaysLoad": true}},
		{Kind: spec.KindMCP, Name: "http", Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "timeout": 60000, "x-junie": map[string]any{"timeout": 120000}, "headersHelper": "secret-helper"}},
		{Kind: spec.KindMCP, Name: "sse", Meta: map[string]any{"type": "sse", "url": "https://example.test/sse", "x-junie": map[string]any{"timeout": 240000}}},
		{Kind: spec.KindMCP, Name: "default", Meta: map[string]any{"command": "server"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	body := adaptertest.ReadFile(t, ".junie/mcp/mcp.json")
	var got struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	for name, timeout := range map[string]float64{"stdio": 900000, "http": 120000, "sse": 240000} {
		if got.Servers[name]["timeout"] != timeout {
			t.Errorf("%s timeout = %v, want %v", name, got.Servers[name]["timeout"], timeout)
		}
	}
	if _, set := got.Servers["default"]["timeout"]; set {
		t.Error("default server gained a timeout")
	}
	for _, key := range []string{"alwaysLoad", "headersHelper"} {
		if strings.Contains(body, key) {
			t.Errorf("Claude field %s reached Junie: %s", key, body)
		}
	}
}
