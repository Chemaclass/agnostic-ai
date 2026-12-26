package kilo

import (
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestPermissionRule_MCPKeyMatchesKiloToolName(t *testing.T) {
	for rule, want := range map[string]string{
		"mcp__my.server__delete":    "my_server_delete",
		"mcp__my.server__*":         "my_server_*",
		"mcp__my-mcp__search":       "my-mcp_search",
		"mcp__git hub__repo.delete": "git_hub_repo_delete",
		"mcp__a\U0001F600__b\u00e9": "a__b_",
	} {
		if got, _, _ := permissionRule(rule); got != want {
			t.Errorf("permissionRule(%q) = %q, want %q", rule, got, want)
		}
	}
}

func TestSettingsPermission_MCPKeysThatMeetKeepTheStricterAction(t *testing.T) {
	settings := []spec.Entry{{Kind: spec.KindSettings, Meta: map[string]any{"permissions": map[string]any{
		"allow": []any{"mcp__my_server__delete"}, "deny": []any{"mcp__my.server__delete"},
	}}}}

	got, _ := settingsPermission(settings, emit.DiscardNotes)

	patterns, ok := got["my_server_delete"].(*emit.OrderedJSON)
	if !ok || len(got) != 1 {
		t.Fatalf("permission = %#v", got)
	}
	if action, _ := patterns.Get(anyPattern); string(action) != `"deny"` {
		t.Errorf("action = %s", action)
	}
}

func TestAgentPermission_DeniesASiblingServerUnderItsToolName(t *testing.T) {
	perms, _ := agentPermission([]string{"mcp__github__*"}, nil, []string{"github", "github.ent"})

	if perms["github_*"] != "allow" || perms["github_ent_*"] != "deny" {
		t.Errorf("permission = %#v", perms)
	}
}

func TestAgentPermission_AllowsAToolOfADottedServer(t *testing.T) {
	perms, _ := agentPermission([]string{"mcp__docs.example__search"}, nil, []string{"docs.example"})

	if perms["docs_example_search"] != "allow" {
		t.Errorf("permission = %#v", perms)
	}
}
