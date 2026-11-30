package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// The on-disk spec filename canonicalises to dash-case (so claude and
// codex collapse onto one file) but the emitted TOML must carry the
// codex runtime identifier — typically an underscored name. `x-codex.name`
// is the override hook for this divergence.
func TestAgentTOML_UsesXCodexNameForRuntimeIdentifier(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "changelog-keeper",
		Body: "instructions",
		Meta: map[string]any{
			"description": "changelog agent",
			"x-codex":     map[string]any{"name": "changelog_keeper"},
		},
	}
	got := agentTOML(a)
	if !strings.Contains(got, `name = "changelog_keeper"`) {
		t.Errorf("expected x-codex.name to override emitted runtime name:\n%s", got)
	}
	if strings.Contains(got, `name = "changelog-keeper"`) {
		t.Errorf("unexpected dashed name still emitted:\n%s", got)
	}
}

func TestAgentTOML_EscapesQuotesAndBackslashes(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "tricky",
		Body: `Body with "quotes" and a \ backslash and a """ run.`,
		Meta: map[string]any{"description": `Says "hi" with a \ slash`},
	}
	got := agentTOML(a)
	for _, want := range []string{
		`description = "Says \"hi\" with a \\ slash"`,
		`Body with \"quotes\" and a \\ backslash and a \"\"\" run.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestAgentTOML_BodyFallsBackToDescription(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "minimal",
		Meta: map[string]any{"description": "describe me"},
	}
	got := agentTOML(a)
	if !strings.Contains(got, `description = "describe me"`) {
		t.Errorf("missing description:\n%s", got)
	}
	if !strings.Contains(got, "describe me\n\"\"\"") {
		t.Errorf("body should fall back to description when empty:\n%s", got)
	}
}

func TestAgentTOML_DescriptionFallsBackToName(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "explorer",
		Body: "Find things.",
	}
	got := agentTOML(a)
	if !strings.Contains(got, `description = "explorer"`) {
		t.Errorf("description should fall back to name:\n%s", got)
	}
}

func TestAgentTOML_XCodexOverridesTopLevel(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "ag",
		Body: "x",
		Meta: map[string]any{
			"model": "gpt-5",
			"x-codex": map[string]any{
				"model": "gpt-5.4",
			},
		},
	}
	got := agentTOML(a)
	if !strings.Contains(got, `model = "gpt-5.4"`) {
		t.Errorf("x-codex.model should win over top-level model:\n%s", got)
	}
	if strings.Contains(got, `model = "gpt-5"`+"\n") {
		t.Errorf("top-level model should not survive once x-codex.model is set:\n%s", got)
	}
}

func TestAgentTOML_GenericToolsNotEmitted(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "scoped",
		Body: "Limited tool set.",
		Meta: map[string]any{
			"tools": []any{"bash", "edit", "read"},
		},
	}
	got := agentTOML(a)
	if strings.Contains(got, "tools") {
		t.Errorf("generic Claude-style tools must not reach Codex TOML:\n%s", got)
	}
}

func TestAgentTOML_XCodexToolsEmitsConfigTable(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "scoped",
		Body: "x",
		Meta: map[string]any{
			"tools": []any{"bash"},
			"x-codex": map[string]any{
				"custom_scalar": "root value",
				"tools": map[string]any{
					"view_image": true,
					"web_search": map[string]any{
						"context_size":    "low",
						"allowed_domains": []any{"go.dev"},
					},
				},
			},
		},
	}
	got := agentTOML(a)
	for _, want := range []string{
		"[tools]",
		"view_image = true",
		"[tools.web_search]",
		`context_size = "low"`,
		`allowed_domains = ["go.dev"]`,
		`custom_scalar = "root value"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("x-codex.tools missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `tools = ["bash"]`) {
		t.Errorf("generic tools leaked into Codex TOML:\n%s", got)
	}
	if strings.Index(got, `custom_scalar = "root value"`) > strings.Index(got, "[tools]") {
		t.Errorf("root scalars must emit before the tools table:\n%s", got)
	}
}

// Agent-scoped mcp_servers passes through x-codex as a nested table so
// codex consumers see real `[mcp_servers.<name>]` headers instead of a
// flattened inline table (which codex would reject).
func TestAgentTOML_XCodexMCPServersEmitsAsNestedTable(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "ag",
		Body: "x",
		Meta: map[string]any{
			"x-codex": map[string]any{
				"mcp_servers": map[string]any{
					"fs": map[string]any{
						"command": "npx",
						"args":    []any{"server-filesystem", "."},
						"env":     map[string]any{"PATH": "/usr/bin"},
					},
				},
			},
		},
	}
	got := agentTOML(a)
	for _, want := range []string{
		"[mcp_servers.fs]",
		`command = "npx"`,
		`args = ["server-filesystem", "."]`,
		`env = { PATH = "/usr/bin" }`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// Scalar lines must come before the [mcp_servers.*] header.
	scalarIdx := strings.Index(got, `description = `)
	tableIdx := strings.Index(got, "[mcp_servers.fs]")
	if scalarIdx == -1 || tableIdx == -1 || scalarIdx > tableIdx {
		t.Errorf("nested table must follow top-level scalars (TOML rule):\n%s", got)
	}
}

func TestAgentTOML_XCodexNestedTablesSortedDeterministically(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "ag",
		Body: "x",
		Meta: map[string]any{
			"x-codex": map[string]any{
				"mcp_servers": map[string]any{
					"zeta":  map[string]any{"command": "z"},
					"alpha": map[string]any{"command": "a"},
				},
			},
		},
	}
	got := agentTOML(a)
	if strings.Index(got, "[mcp_servers.alpha]") > strings.Index(got, "[mcp_servers.zeta]") {
		t.Errorf("nested tables must emit in sorted order:\n%s", got)
	}
}

// Full emit -> decode round-trip: agent.toml with embedded
// `[mcp_servers.fs]` decodes back into the original Go map shape so the
// import path sees the same values it would on a fresh project.
func TestEmit_Agent_XCodexMCPServersDecodesBackToInput(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindAgent,
			Name: "scoped",
			Body: "do things",
			Meta: map[string]any{
				"description": "scoped agent",
				"x-codex": map[string]any{
					"mcp_servers": map[string]any{
						"fs": map[string]any{
							"command": "npx",
							"args":    []any{"server-filesystem", "."},
						},
					},
				},
			},
		},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".codex/agents/scoped.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if _, err := toml.Decode(string(data), &doc); err != nil {
		t.Fatalf("emitted TOML did not decode: %v\n%s", err, data)
	}
	mcps, _ := doc["mcp_servers"].(map[string]any)
	fs, _ := mcps["fs"].(map[string]any)
	if got, _ := fs["command"].(string); got != "npx" {
		t.Errorf("command lost on round-trip, got %q\n%s", got, data)
	}
	args, _ := fs["args"].([]any)
	if len(args) != 2 || args[0] != "server-filesystem" {
		t.Errorf("args lost on round-trip, got %v\n%s", args, data)
	}
}

func TestAgentTOML_NicknameCandidatesIgnoresNonStringSlice(t *testing.T) {
	a := spec.Entry{
		Kind: spec.KindAgent,
		Name: "ag",
		Body: "x",
		Meta: map[string]any{
			"x-codex": map[string]any{
				"nickname_candidates": []any{"Atlas", 42}, // mixed types: skip
			},
		},
	}
	got := agentTOML(a)
	if strings.Contains(got, "nickname_candidates") {
		t.Errorf("non-string slice should be skipped:\n%s", got)
	}
}

// Current Codex keeps the parent session's sandbox for a custom agent
// (openai/codex#39299), so one note counts every agent file that still
// carries sandbox_mode, from readonly or x-codex, and the key stays.
func TestEmit_NotesAgentSandboxModeHasNoEffect(t *testing.T) {
	dir := testutil.TempCwd(t)
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })

	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "reviewer", Body: "b", Meta: map[string]any{"readonly": true}},
		{Kind: spec.KindAgent, Name: "builder", Body: "b", Meta: map[string]any{
			"x-codex": map[string]any{"sandbox_mode": "workspace-write"}}},
		{Kind: spec.KindAgent, Name: "omitted", Body: "b", Meta: map[string]any{
			"readonly": true, "x-codex": map[string]any{"sandbox_mode": nil}}},
		{Kind: spec.KindAgent, Name: "writer", Body: "b", Meta: map[string]any{"readonly": false}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()

	want := "note: `sandbox_mode` on 2 agents has no effect on codex (`readonly: true` also writes it;"
	if got := buf.String(); strings.Count(got, want) != 1 {
		t.Errorf("want one note %q, got: %s", want, got)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".codex", "agents", "reviewer.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `sandbox_mode = "read-only"`) {
		t.Errorf("readonly agent lost sandbox_mode: %s", data)
	}
}

func TestEmit_NotesAgentSessionSettingsHaveNoEffect(t *testing.T) {
	dir := testutil.TempCwd(t)
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	entries := []spec.Entry{
		{Kind: spec.KindAgent, Name: "reviewer", Body: "b", Meta: map[string]any{"x-codex": map[string]any{
			"approval_policy": "never", "model_provider": "custom", "mcp_servers": map[string]any{"fs": map[string]any{"command": "npx"}}, "service_tier": "fast",
		}}},
		{Kind: spec.KindAgent, Name: "builder", Body: "b", Meta: map[string]any{"x-codex": map[string]any{
			"approval_policy": "on-request", "model_provider": "openai", "mcp_servers": map[string]any{"docs": map[string]any{"url": "https://example.invalid/mcp"}}, "service_tier": "flex",
		}}},
		{Kind: spec.KindAgent, Name: "omitted", Body: "b", Meta: map[string]any{"x-codex": map[string]any{
			"approval_policy": nil, "model_provider": nil, "mcp_servers": nil, "service_tier": nil,
		}}},
		{Kind: spec.KindAgent, Name: "supported", Body: "b", Meta: map[string]any{"x-codex": map[string]any{
			"model": "gpt-6.1-sol", "features": map[string]any{"shell_tool": false}, "skills": map[string]any{"config": []any{map[string]any{"path": "skills/review", "enabled": false}}},
		}}},
	}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()
	for _, key := range []string{"approval_policy", "model_provider", "mcp_servers", "service_tier"} {
		want := "note: `" + key + "` on 2 agents has no effect on codex ("
		if got := buf.String(); strings.Count(got, want) != 1 {
			t.Errorf("want one note %q, got: %s", want, got)
		}
	}
	if strings.Contains(buf.String(), "`features`") || strings.Contains(buf.String(), "`skills`") || strings.Contains(buf.String(), "`model`") {
		t.Errorf("supported agent keys got a note: %s", buf)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".codex", "agents", "reviewer.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`approval_policy = "never"`, `model_provider = "custom"`, "[mcp_servers.fs]", `command = "npx"`, `service_tier = "fast"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("pass-through lost %q: %s", want, data)
		}
	}
	omitted, err := os.ReadFile(filepath.Join(dir, ".codex", "agents", "omitted.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"approval_policy", "model_provider", "mcp_servers", "service_tier"} {
		if strings.Contains(string(omitted), key) {
			t.Errorf("null key %s was written: %s", key, omitted)
		}
	}
}
