package crush

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		ExpectedPaths: map[spec.Kind][]string{
			spec.KindIgnore: {".crushignore"},
			spec.KindSkill:  {".agents/skills/uno/SKILL.md", ".agents/skills/dos/SKILL.md", ".agents/skills/tres/SKILL.md"},
			spec.KindMCP:    {"crush.json"},
			spec.KindHook:   {"crush.json"},
		},
		// Rules reach Crush through the AGENTS.md entry point sync writes.
		UnwrittenKinds:     []spec.Kind{spec.KindRule},
		HeaderlessSuffixes: []string{".json"},
	})
}

// kitSinkBundle returns a Bundle exercising every kind the crush
// adapter emits directly: three skills, three MCPs (stdio + http +
// disabled-with-command so all buildMCPEntry transport branches run),
// and a PreToolUse hook. Rules are included too since KindRule is
// declared in caps.Supports, even though this adapter never writes
// them itself (see crush.go).
func kitSinkBundle() spec.Bundle {
	entries := []spec.Entry{
		{Kind: spec.KindIgnore, Name: "exclusions", Body: "private/"},
		{Kind: spec.KindRule, Name: "r1", Path: "rules/r1.md", Body: "rule 1 body"},
		{Kind: spec.KindRule, Name: "r2", Path: "rules/r2.md", Body: "rule 2 body"},
		{Kind: spec.KindRule, Name: "r3", Path: "rules/r3.md", Body: "rule 3 body"},
		{Kind: spec.KindSkill, Name: "uno", Path: "skills/uno/SKILL.md", Body: "uno skill body"},
		{Kind: spec.KindSkill, Name: "dos", Path: "skills/dos/SKILL.md", Body: "dos skill body"},
		{Kind: spec.KindSkill, Name: "tres", Path: "skills/tres/SKILL.md", Body: "tres skill body"},
		{
			Kind: spec.KindMCP, Name: "stdio-server",
			Meta: map[string]any{"command": "npx", "args": []any{"-y", "@modelcontextprotocol/server-filesystem"}},
		},
		{
			Kind: spec.KindMCP, Name: "http-server",
			Meta: map[string]any{
				"type": "http", "url": "https://example.test/mcp",
				"oauth": true, "oauth_client_id": "client-abc", "oauth_callback_port": 8090,
				"sessionless":     true,
				"channel_enabled": true, "channel_reply": channelReply(),
				"enabled_tools": []any{"read_file"}, "disabled_tools": []any{"delete_file"},
				"timeout": 1500,
			},
		},
		{
			Kind: spec.KindMCP, Name: "disabled-server",
			Meta: map[string]any{"command": "x", "disabled": true, "channel_enabled": false},
		},
		{
			Kind: spec.KindHook, Name: "no-rm-rf",
			Meta: map[string]any{"event": "PreToolUse", "matcher": "^bash$", "command": "./hooks/no-rm-rf.sh", "timeout": 10},
		},
		// A snake_case spelling of the same event, so the golden pins
		// that it lands under the canonical PreToolUse key (#731).
		{
			Kind: spec.KindHook, Name: "audit-edit",
			Meta: map[string]any{"event": "pre_tool_use", "matcher": "^edit$", "command": "./hooks/audit-edit.sh"},
		},
		{
			Kind: spec.KindHook, Name: "notify-start",
			Meta: map[string]any{"event": "session_start", "command": "echo started"},
		},
		{
			Kind: spec.KindHook, Name: "audit-result",
			Meta: map[string]any{"event": "PostToolUse", "matcher": "^bash$", "command": "echo completed"},
		},
	}
	return spec.NewBundle(entries)
}
