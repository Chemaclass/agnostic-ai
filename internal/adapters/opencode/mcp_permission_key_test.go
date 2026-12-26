package opencode

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestTranslateRule_MCPKeyMatchesOpenCodeToolName(t *testing.T) {
	for rule, want := range map[string]string{
		"mcp__my.server__delete":    "my_server_delete",
		"mcp__my.server__*":         "my_server_*",
		"mcp__my-mcp__search":       "my-mcp_search",
		"mcp__git hub__repo.delete": "git_hub_repo_delete",
		"mcp__a\U0001F600__b\u00e9": "a___b_",
	} {
		if got, _, _ := translateRule(rule); got != want {
			t.Errorf("translateRule(%q) = %q, want %q", rule, got, want)
		}
	}
}

func TestBuildPermissions_MCPKeysThatMeetKeepTheStricterAction(t *testing.T) {
	settings := []spec.Entry{{Kind: spec.KindSettings, Meta: map[string]any{"permissions": map[string]any{
		"allow": []any{"mcp__my_server__delete"}, "deny": []any{"mcp__my.server__delete"},
		"ask": []any{"mcp__my_server__list", "mcp__my.server__list"},
	}}}}

	got, _ := buildPermissions(settings, emit.DiscardNotes)

	if got["my_server_delete"] != "deny" || got["my_server_list"] != "ask" || len(got) != 2 {
		t.Errorf("permission = %#v", got)
	}
}

func TestAgentPermission_DeniesASiblingServerUnderItsToolName(t *testing.T) {
	project := &agentProject{rules: builtinPermission, servers: []string{"my.server", "my.server.ent"}}

	perms, _ := agentPermission([]string{"mcp__my.server"}, project)

	if perms["my_server_*"] != "allow" || perms["my_server_ent_*"] != "deny" {
		t.Errorf("permission = %#v", perms)
	}
}
