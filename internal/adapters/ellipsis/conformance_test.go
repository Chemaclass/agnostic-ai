package ellipsis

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

// kitSinkBundle exercises every kind the adapter declares: a root and a
// scoped review, an environment spec, an HTTP and a stdio MCP server, and
// the settings spec that names the reviewer and selects the environment.
// Rules, agents, and skills are left out on purpose; Ellipsis reads none
// of them from these files.
func kitSinkBundle() spec.Bundle {
	return spec.NewBundle([]spec.Entry{
		review("root", "", "Check the changed code for correctness."),
		review("backend", "backend", "Check that handlers use a repository."),
		settings(map[string]any{
			"pull_requests": map[string]any{"draft": false},
			"reviewer":      reviewer(nil),
			"combine": map[string]any{"claude_code": map[string]any{
				"prompt": "Approve at 2 or less. Request changes at 5 or more.",
				"model":  "claude-opus-5-5",
			}},
			"budget": map[string]any{"session": 3},
			"environment": selected(map[string]any{
				"compute": map[string]any{"cpu": 2, "memory": "8GB", "timeout": "30m", "idle": "5m"},
				"hooks": map[string]any{
					"build_base":   map[string]any{"inputs": []any{"api-repo/package.json", "api-repo/package-lock.json"}},
					"before_start": "cd /sandbox/api-repo\ntest -d node_modules\n",
					"validate":     "command -v jq\n",
				},
				"variables": []any{map[string]any{"name": "NPM_TOKEN"}, map[string]any{"name": "NODE_ENV", "value": "test"}},
				"mcp":       []any{"slack"},
			}),
		}),
		environmentSpec(map[string]any{"install": "npm ci", "setup": "npm run build --if-present"}),
		httpServer("internal-tools"),
		mcpSpec("repo-tools", map[string]any{
			"command": "node",
			"args":    []any{"/sandbox/api-repo/scripts/mcp-server.js"},
			"env":     map[string]any{"API_TOKEN": "${REPO_TOOLS_TOKEN}"},
		}),
	})
}

func TestEmit_Conformance(t *testing.T) {
	adaptertest.RunConformance(t, adaptertest.Conformance{
		Adapter: New(),
		Bundle:  kitSinkBundle(),
		ExpectedText: map[spec.Kind]adaptertest.FileText{
			spec.KindReview:      {Path: reviewFile, AnyOf: []string{"Check the changed code for correctness."}},
			spec.KindSettings:    {Path: reviewFile, AnyOf: []string{"model: claude-opus-5-5"}},
			spec.KindEnvironment: {Path: environmentFile, AnyOf: []string{"cd /sandbox/api-repo\n      npm ci"}},
			spec.KindMCP:         {Path: environmentFile, AnyOf: []string{"Bearer ${TOOLS_TOKEN}"}},
		},
	})
}

// Ellipsis reads YAML, so the header must be a comment on line 1.
func TestEmit_HeaderIsTheFirstLine(t *testing.T) {
	dir := testutil.TempCwd(t)
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), kitSinkBundle(), &config.Config{}, false); err != nil {
		t.Fatalf("emit: %v", err)
	}
	paths := testutil.WalkRel(t, dir)
	if len(paths) == 0 {
		t.Fatal("kit-sink bundle emitted nothing")
	}
	for _, rel := range paths {
		content := adaptertest.ReadFile(t, filepath.Join(dir, rel))
		if !strings.HasPrefix(content, "# ") {
			t.Errorf("%s must start with a comment header, got:\n%s", rel, adaptertest.HeadFor(t, []byte(content)))
		}
	}
}
