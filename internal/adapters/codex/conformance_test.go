package codex

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		Config: &config.Config{
			Outputs: map[string]config.Output{
				"codex": {RulesFile: "AGENTS-rules.md", CommandsDir: ".codex/prompts"},
			},
		},
		NoWarningsConfig: &config.Config{},
		HeaderConfig: &config.Config{
			Outputs: map[string]config.Output{
				"codex": {RulesFile: "AGENTS-rules.md"},
			},
		},
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindAgent:       {".codex/agents/alpha.toml", ".codex/agents/beta.toml", ".codex/agents/gamma.toml"},
			spec.KindSkill:       {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindRule:        {"AGENTS-rules.md"},
			spec.KindHook:        {".codex/hooks.json"},
			spec.KindMCP:         {".codex/config.toml"},
			spec.KindCommand:     {".codex/prompts/cmd-one.md", ".codex/prompts/cmd-two.md", ".codex/prompts/cmd-three.md"},
			spec.KindSettings:    {".codex/config.toml"},
			spec.KindEnvironment: {".codex/environments/environment.toml"},
		},
		// Reviews land in the root and scoped AGENTS.md, which sync writes;
		// internal/cli's TestSync_CodexReviewsLandInAgentsMD covers them.
		UnwrittenKinds:     []spec.Kind{spec.KindReview},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle that exercises every spec kind the
// codex adapter declares in caps.Supports. Tests that want to assert
// against the full emit footprint reuse this fixture rather than
// hand-rolling minimal cases that only hit one code path. Includes an
// mcp_tool hook and the required/timeout/oauth/scopes MCP fields from
// #693.
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "alpha", Path: "agents/alpha.md", Body: "alpha body", Meta: map[string]any{"model": "terra"}},
		{Kind: spec.KindAgent, Name: "beta", Path: "agents/beta.md", Body: "beta body"},
		{Kind: spec.KindAgent, Name: "gamma", Path: "agents/gamma.md", Body: "gamma body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{
			Kind: spec.KindHook, Name: "fmt-go",
			Meta: map[string]any{
				"event": "PostToolUse", "matcher": "Edit", "command": "gofmt -w",
				"additionalContextLimit": 2000,
			},
		},
		{
			Kind: spec.KindHook, Name: "lint-pre",
			Meta: map[string]any{
				"event": "PreToolUse", "matcher": "Write", "command": "echo pre",
				"async": true,
			},
		},
		{
			Kind: spec.KindHook, Name: "session-start",
			Meta: map[string]any{"event": "SessionStart", "command": "echo session"},
		},
		{Kind: spec.KindHook, Name: "before-model", Meta: map[string]any{"event": "PreModelRequest", "command": "echo before"}},
		{Kind: spec.KindHook, Name: "after-model", Meta: map[string]any{"event": "PostModelRequest", "command": "echo after"}},
		{
			Kind: spec.KindHook, Name: "scan-patch",
			Meta: map[string]any{
				"event": "PostToolUse", "matcher": "Write|Edit", "type": "mcp_tool",
				"server": "scanner", "tool": "scan_patch",
				"input": map[string]any{"patch": "${tool_input.command}"},
			},
		},
		{
			Kind: spec.KindEnvironment, Name: "dev", Path: "environments/dev.yaml",
			Meta: map[string]any{
				"name": "dev", "setup": "npm ci", "cleanup": "make stop",
				"dev-commands": []any{map[string]any{"name": "Dashboard", "command": "npm run dev"}},
			},
		},
		{Kind: spec.KindCommand, Name: "cmd-one", Path: "commands/cmd-one.md", Body: "cmd one body"},
		{Kind: spec.KindCommand, Name: "cmd-two", Path: "commands/cmd-two.md", Body: "cmd two body"},
		{Kind: spec.KindCommand, Name: "cmd-three", Path: "commands/cmd-three.md", Body: "cmd three body"},
		{Kind: spec.KindSettings, Name: "defaults", Path: "settings/defaults.yaml", Meta: map[string]any{"model": "terra"}},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{
				"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"},
				"cwd":                         "/workspace",
				"enabled_tools":               []any{"read_file"},
				"disabled_tools":              []any{"delete_file"},
				"required":                    true,
				"startup_timeout_sec":         2.5,
				"tool_timeout_sec":            90,
				"default_tools_approval_mode": "writes",
				"environment_id":              "devbox",
			},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp", "auth": "oauth",
				"http_headers_helper": "./scripts/mcp-headers.sh",
				"oauth": map[string]any{
					"client_id":     "abc123",
					"callback_url":  "https://localhost/callback",
					"callback_port": 8765,
				},
				"scopes":         []any{"repo", "read:org"},
				"oauth_resource": "https://example.test/mcp",
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true},
		},
	}
	return spec.NewBundle(entries)
}
