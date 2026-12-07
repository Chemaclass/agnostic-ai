package adapters

import (
	"slices"
	"strings"
	"testing"
)

func TestMCPEnvRefs_AugmentWritesDollarReferences(t *testing.T) {
	out, notes := emitEnvRefs(t, "augment")
	for _, want := range []string{`"GITHUB_TOKEN": "${GITHUB_TOKEN}"`, `"Authorization": "Bearer ${API_KEY}"`, `"X-Mixed": "team-${TEAM_ID}"`, `"DEBUG": "1"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
	if strings.Contains(notes, "no environment reference form") {
		t.Errorf("augment documents a reference form, got notes:\n%s", notes)
	}
}

func TestMCPURLArgsRefs_AugmentKeepsServers(t *testing.T) {
	kept, notes := rewriteURLArgs(t, "augment", urlArgsRefMCPs())
	if got := kept["api"]["url"]; got != "https://${API_HOST}/mcp" {
		t.Errorf("url = %v", got)
	}
	args, _ := kept["gh"]["args"].([]any)
	if want := []any{"--token", "${GH_TOKEN}", "--root", "${workspaceFolder}", "--plain"}; !slices.Equal(args, want) {
		t.Errorf("args = %v, want %v", args, want)
	}
	if notes != "" {
		t.Errorf("supported references should have no notes:\n%s", notes)
	}
}
