package kiro

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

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
			spec.KindRule:     {".kiro/steering/r1.md", ".kiro/steering/r2.md", ".kiro/steering/r3.md"},
			spec.KindAgent:    {".kiro/agents/alpha.md", ".kiro/agents/beta.md", ".kiro/agents/gamma.md"},
			spec.KindSkill:    {".kiro/skills/uno/SKILL.md", ".kiro/skills/dos/SKILL.md", ".kiro/skills/tres/SKILL.md"},
			spec.KindCommand:  {".kiro/prompts/review.md"},
			spec.KindMCP:      {".kiro/settings/mcp.json"},
			spec.KindHook:     {".kiro/hooks/fmt-go.json", ".kiro/hooks/lint-pre.json", ".kiro/hooks/session-start.json", ".kiro/hooks/review-stop.json"},
			spec.KindIgnore:   {".kiroignore"},
			spec.KindSettings: {".kiro/settings/cli.json"},
		},
		HeaderlessSuffixes: []string{".json"},
	})
}

// Prompts have no frontmatter. `.kiroignore` is a gitignore-syntax file,
// not one of Kiro's Markdown surfaces. JSON has no frontmatter either.
func TestEmit_MarkdownSurfacesStartWithFrontmatter(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}

	var checked int
	for _, rel := range testutil.WalkRel(t, dir) {
		if strings.HasPrefix(rel, ".agnostic-ai/") || strings.HasSuffix(rel, ".json") ||
			rel == defaultIgnoreFile || strings.HasPrefix(rel, defaultCommandsDir+"/") {
			continue
		}
		content := adaptertest.ReadFile(t, filepath.Join(dir, rel))
		if !strings.HasPrefix(content, "---\n") {
			t.Errorf("%s must start with frontmatter, got:\n%s", rel, adaptertest.HeadFor(t, []byte(content)))
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("no Markdown surface inspected; kit-sink bundle likely emitted nothing")
	}
}

// kitSinkBundle returns a Bundle exercising every kind the kiro
// adapter declares in caps.Supports, including command hooks with an
// explicit zero timeout and a native agent action without a command.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body", Meta: map[string]any{"globs": "**/*.go"}},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body", Meta: map[string]any{"globs": "**/*.ts"}},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body"},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Meta: map[string]any{"tools": []any{"mcp__stdio-server", "mcp__stdio-server__read_file"}}, Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body", Meta: map[string]any{"description": "handles uno"}},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body", Meta: map[string]any{"description": "handles dos"}},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body", Meta: map[string]any{"description": "handles tres"}},
		{Kind: spec.KindCommand, Name: "review", Path: "commands/review.md", Body: "Review ${1} through ${10}. All: ${@}. Legacy: $ARGUMENTS.", Meta: map[string]any{"description": "Review changes"}},
		{
			Kind: spec.KindHook, Name: "permission",
			Meta: map[string]any{"event": "PermissionRequest", "matcher": "^read_file$", "command": "echo audit"},
		},
		{
			Kind: spec.KindHook, Name: "fmt-go",
			Meta: map[string]any{
				"event": "PostToolUse", "matcher": "Edit", "command": "gofmt -w",
				"description": "Format Go files after an edit.",
			},
		},
		{
			Kind: spec.KindHook, Name: "lint-pre",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "Write", "command": "echo pre"},
		},
		{
			Kind: spec.KindHook, Name: "session-start",
			Meta: map[string]any{"event": "SessionStart", "command": "echo session", "timeout": 0},
		},
		{
			Kind: spec.KindHook, Name: "review-stop",
			Meta: map[string]any{
				"event": "Stop",
				"x-kiro": map[string]any{
					"action": map[string]any{"type": "agent", "prompt": "Check the result."},
				},
			},
		},
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{"model": "claude-sonnet-4.6"}},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"autoApprove": []any{"read_file"}, "disabledTools": []any{"delete_file"},
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"oauth": map[string]any{
					"clientId":    "client-abc",
					"mode":        "browser",
					"redirectUri": "http://localhost:7778/oauth/callback",
					"oauthScopes": []any{"files:read"},
				},
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
		{Kind: spec.KindHook, Name: "portable-shell", Meta: map[string]any{"on": "before-tool", "match": "shell", "command": "echo check"}},
		{Kind: spec.KindHook, Name: "portable-edit", Meta: map[string]any{"on": "before-tool", "match": "edit", "command": "echo check"}},
		{Kind: spec.KindHook, Name: "portable-mcp", Meta: map[string]any{"on": "before-tool", "match": "mcp:git", "command": "echo check"}},
		{Kind: spec.KindIgnore, Name: "secrets", Path: "ignore/secrets.md", Body: "*.env\nsecrets/"},
	}
	return spec.NewBundle(entries)
}
