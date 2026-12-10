package kilo

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindIgnore:   {".kilocodeignore"},
			spec.KindRule:     {".kilo/rules/r1.md", ".kilo/rules/r2.md", ".kilo/rules/r3.md"},
			spec.KindAgent:    {".kilo/agents/alpha.md", ".kilo/agents/beta.md", ".kilo/agents/gamma.md"},
			spec.KindSkill:    {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindCommand:  {".kilo/commands/cmd-one.md", ".kilo/commands/cmd-two.md", ".kilo/commands/cmd-three.md"},
			spec.KindHook:     {".kilo/plugin/fmt-go.ts", ".kilo/plugin/notify-idle.ts"},
			spec.KindMCP:      {"kilo.jsonc"},
			spec.KindSettings: {"kilo.jsonc"},
		},
		HeaderlessSuffixes: []string{".jsonc"},
	})
}

// Rule files render as a plain "# <name>" heading, and hook plugin modules
// are TypeScript; neither has frontmatter. The ignore file is
// gitignore syntax, so its header is a comment on line 1.
func TestEmit_MarkdownSurfacesStartWithFrontmatter(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}

	var checked int
	for _, rel := range testutil.WalkRel(t, dir) {
		if strings.HasPrefix(rel, ".agnostic-ai/") || strings.HasSuffix(rel, ".jsonc") {
			continue
		}
		content := adaptertest.ReadFile(t, filepath.Join(dir, rel))
		switch {
		case rel == defaultIgnoreFile:
			if !strings.HasPrefix(content, "# "+header.Marker) {
				t.Errorf("%s must start with a comment header, got:\n%s", rel, adaptertest.HeadFor(t, []byte(content)))
			}
		case strings.HasPrefix(rel, defaultRulesDir), strings.HasPrefix(rel, defaultPluginsDir):
		case !strings.HasPrefix(content, "---\n"):
			t.Errorf("%s must start with frontmatter, got:\n%s", rel, adaptertest.HeadFor(t, []byte(content)))
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("no file inspected; kit-sink bundle likely emitted nothing")
	}
}

// kitSinkBundle returns a Bundle exercising every kind the kilo
// adapter declares in caps.Supports (Settings, Rule, Agent, Skill,
// Command, Hook, MCP, Ignore), with three specimens per kind except
// Settings, Ignore and Hook. "disabled-server" actually sets `disabled: true` (B9, target-audit 2026-08-01
// follow-up: the fixture was named for a server that never carried the
// flag, so the kit sink emitted with no disable state at all before
// and after the #518 schema fix; this fixture now exercises the path
// its name promises). Skill names (uno/dos/tres) match every other
// `.agents/skills/` writer's kit-sink fixture so the golden output can
// diff byte-for-byte against theirs (target-audit 2026-08-01).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{"model": "example/model", "permissions": map[string]any{"allow": []any{"Write"}, "deny": []any{"Edit(.env)"}}}},
		{Kind: spec.KindIgnore, Name: "exclusions", Body: "private/"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Meta: map[string]any{"description": "handles alpha"}, Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Meta: map[string]any{"description": "handles beta", "model": "opus"}, Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Meta: map[string]any{"description": "handles gamma", "tools": []any{"Read(src/**)", "Edit(docs/**)"}}, Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindCommand, Name: "cmd-one", Path: "commands/cmd-one.md", Meta: map[string]any{"description": "cmd one"}, Body: "cmd one body"},
		{Kind: spec.KindCommand, Name: "cmd-two", Path: "commands/cmd-two.md", Meta: map[string]any{"description": "cmd two", "agent": "code"}, Body: "cmd two body"},
		{Kind: spec.KindCommand, Name: "cmd-three", Path: "commands/cmd-three.md", Meta: map[string]any{"description": "cmd three", "model": "gpt-5.5", "variant": "high"}, Body: "cmd three body"},
		// Both plugin shapes: a tool hook keyed directly on the returned
		// object, and a bus event routed through the single `event` hook.
		{
			Kind: spec.KindHook, Name: "fmt-go", Path: "hooks/fmt-go.yaml",
			Meta: map[string]any{"event": "PostToolUse", "matcher": "edit", "command": "gofmt -w ."},
		},
		{
			Kind: spec.KindHook, Name: "notify-idle", Path: "hooks/notify-idle.yaml",
			Meta: map[string]any{"event": "session.idle", "command": "echo done"},
		},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "timeout": 0},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
	}
	return spec.NewBundle(entries)
}
