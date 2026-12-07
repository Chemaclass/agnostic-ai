package codex

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func emitHelperEnvVars(t *testing.T, meta map[string]any) (toml, notes string) {
	t.Helper()
	dir := testutil.TempCwd(t)
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	entries := []spec.Entry{{Kind: spec.KindMCP, Name: "hh", Meta: meta}}
	if err := New().Emit(emit.NewSession(), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	emit.FlushCoverageNotes()
	return readFile(t, filepath.Join(dir, ".codex/config.toml")), buf.String()
}

func helperEnvVarsMeta(vars any, helper string) map[string]any {
	return map[string]any{
		"type": "http", "url": "http://127.0.0.1:8080/mcp",
		"http_headers_helper": helper, "http_headers_helper_env_vars": vars,
	}
}

func TestEmit_MCP_HTTPWritesHeadersHelperEnvVars(t *testing.T) {
	got, notes := emitHelperEnvVars(t, helperEnvVarsMeta([]any{"API_TOKEN", "TEAM"}, "/usr/local/bin/mcp-headers"))
	if !strings.Contains(got, `http_headers_helper_env_vars = ["API_TOKEN", "TEAM"]`) {
		t.Errorf("missing http_headers_helper_env_vars in %s", got)
	}
	if !strings.Contains(notes, "user or administrator entry") {
		t.Errorf("want a note that a project entry grants nothing:\n%s", notes)
	}
	if strings.Contains(notes, "absolute") {
		t.Errorf("an absolute helper needs no path note:\n%s", notes)
	}
}

func TestEmit_MCP_HeadersHelperEnvVarsKeepsEmptyList(t *testing.T) {
	got, _ := emitHelperEnvVars(t, helperEnvVarsMeta([]any{}, "/usr/local/bin/mcp-headers"))
	if !strings.Contains(got, "http_headers_helper_env_vars = []\n") {
		t.Errorf("an empty list clears an inherited grant and must be written:\n%s", got)
	}
}

func TestEmit_MCP_HeadersHelperEnvVarsNeedsAbsoluteHelper(t *testing.T) {
	_, notes := emitHelperEnvVars(t, helperEnvVarsMeta([]any{"API_TOKEN"}, "./scripts/mcp-headers.sh"))
	if !strings.Contains(notes, "needs an absolute http_headers_helper path") {
		t.Errorf("want the absolute path note:\n%s", notes)
	}
}

func TestEmit_MCP_StdioLeavesOutHeadersHelperEnvVars(t *testing.T) {
	got, notes := emitHelperEnvVars(t, map[string]any{"command": "node", "http_headers_helper_env_vars": []any{"API_TOKEN"}})
	if strings.Contains(got, "http_headers_helper_env_vars") {
		t.Errorf("stdio must not carry the key:\n%s", got)
	}
	if !strings.Contains(notes, "http_headers_helper_env_vars is left out") {
		t.Errorf("want a note naming the key:\n%s", notes)
	}
}

func TestUserMCPServerTables_HeadersHelperEnvVarsHasNoProjectNote(t *testing.T) {
	buf := &strings.Builder{}
	prev := emit.Warner()
	emit.SetWarner(buf)
	t.Cleanup(func() { emit.SetWarner(prev) })
	emit.ResetCoverageNotes()
	t.Cleanup(emit.ResetCoverageNotes)

	tables := New().UserMCPServerTables([]spec.Entry{{Kind: spec.KindMCP, Name: "hh", Meta: helperEnvVarsMeta([]any{"API_TOKEN"}, "/usr/local/bin/mcp-headers")}})
	if !strings.Contains(tables["hh"], `http_headers_helper_env_vars = ["API_TOKEN"]`) {
		t.Errorf("user table lacks the key: %s", tables["hh"])
	}
	emit.FlushCoverageNotes()
	if strings.Contains(buf.String(), "user or administrator") {
		t.Errorf("a user entry needs no scope note:\n%s", buf.String())
	}
}

func TestEmit_MCP_HeadersHelperEnvVarsWithoutHelperSaysItIsMissing(t *testing.T) {
	_, notes := emitHelperEnvVars(t, map[string]any{
		"type": "http", "url": "http://127.0.0.1:8080/mcp",
		"http_headers_helper_env_vars": []any{"API_TOKEN"},
	})
	if !strings.Contains(notes, "needs an http_headers_helper with an absolute path") || strings.Contains(notes, `"" is not one`) {
		t.Errorf("want a missing-helper note:\n%s", notes)
	}
}

func TestEmit_MCP_HeadersHelperEnvVarsNotesNonStringItem(t *testing.T) {
	got, notes := emitHelperEnvVars(t, helperEnvVarsMeta([]any{"API_TOKEN", 7}, "/usr/local/bin/mcp-headers"))
	if !strings.Contains(got, `http_headers_helper_env_vars = ["API_TOKEN"]`) {
		t.Errorf("want the string item kept:\n%s", got)
	}
	if !strings.Contains(notes, "keeps only its string items") {
		t.Errorf("want a note for the dropped item:\n%s", notes)
	}
}
