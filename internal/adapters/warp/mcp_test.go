package warp

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// docs.warp.dev/agents/capabilities/mcp documents `working_directory`
// ("Working directory path where the command is run, used for resolving
// relative paths") on the CLI Server (Command) table, and warns to
// "Always set `working_directory` explicitly when your MCP server
// command or args include relative paths." That is Warp's own name for
// the cross-tool spec's `cwd` field, which the shared MCP builder never
// read at all, so it reached `.warp/.mcp.json` for no target. See #606.
func TestEmit_MCP_StdioWritesWorkingDirectory(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"args":    []any{"-y", "@acme/mcp"},
				"cwd":     "./backend",
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if !strings.Contains(got, `"working_directory": "./backend"`) {
		t.Errorf("missing working_directory in %s", got)
	}
	if strings.Contains(got, `"cwd"`) {
		t.Errorf("cwd must be renamed to working_directory, not passed through verbatim:\n%s", got)
	}
}

// No cwd in the spec means no working_directory key, not an empty one.
func TestEmit_MCP_NoWorkingDirectoryWhenCwdUnset(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if strings.Contains(got, "working_directory") {
		t.Errorf("unexpected working_directory with no cwd set:\n%s", got)
	}
}

// working_directory is documented only on the CLI Server (Command) tab;
// a remote entry's `cwd` (meaningless for a server the user does not
// launch) must not leak the key either.
func TestEmit_MCP_RemoteServerIgnoresCwd(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "remote",
			Meta: map[string]any{"type": "http", "url": "https://example.test/mcp", "cwd": "./backend"},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if strings.Contains(got, "working_directory") || strings.Contains(got, `"cwd"`) {
		t.Errorf("remote entry must not emit a working directory:\n%s", got)
	}
}

// description, disabled, and roots came from the shared
// emit.MCPSchemaServersMapNoType path this adapter used before #606 and
// carried through that split unexamined. Warp publishes two closed
// property tables (CLI Server: command, args, env, working_directory;
// URL Server: url, headers) and names none of the three anywhere, so
// #641 stopped emitting them.
func TestEmit_MCP_DescriptionDisabledAndRootsNoLongerEmit(t *testing.T) {
	dir := testutil.TempCwd(t)
	notes, buf := adaptertest.NewNotes()

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command":     "npx",
				"description": "Filesystem access",
				"disabled":    true,
				"roots": []any{
					map[string]any{"uri": "file:///workspace", "name": "workspace"},
				},
			},
		},
	}
	if err := New().Emit(emit.NewSession(notes), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	for _, unwanted := range []string{`"description"`, `"disabled"`, `"roots"`, `"uri"`} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, got)
		}
	}
	if !strings.Contains(got, `"command": "npx"`) {
		t.Errorf("documented fields must survive: %s", got)
	}

	notes.FlushCoverageNotes()
	if !strings.Contains(buf.String(), "`disabled` on 1 mcp has no effect on warp") {
		t.Errorf("expected a field no-op note for disabled, got: %s", buf.String())
	}
}

// description and roots stay reachable through x-warp for anyone who
// wants them written anyway, the same escape hatch the workflow
// renderer already offers. Undocumented keys go in namespaced, never
// promoted from a top-level spec field.
func TestEmit_MCP_UndocumentedFieldsReachableViaXWarp(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP,
			Name: "fs",
			Meta: map[string]any{
				"command": "npx",
				"x-warp":  map[string]any{"description": "Filesystem access"},
			},
		},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if !strings.Contains(got, `"description": "Filesystem access"`) {
		t.Errorf("missing x-warp passthrough in %s", got)
	}
}

// A stdio entry carrying `args` but no `command` has nothing to launch.
// docs.warp.dev/agents/capabilities/mcp marks `command` required on the
// CLI Server (Command) table, so the whole entry is dropped rather than
// written without it. Until #753 the missing key was simply omitted and
// the rest reached `.warp/.mcp.json` as a live server Warp cannot run.
func TestEmit_MCP_StdioWithoutCommandIsSkipped(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP, Name: "broken-stdio",
			Meta: map[string]any{"type": "stdio", "args": []any{"--flag"}},
		},
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if strings.Contains(got, "broken-stdio") || strings.Contains(got, "--flag") {
		t.Errorf("entry with no command must be skipped, got:\n%s", got)
	}
	if !strings.Contains(got, `"command": "npx"`) {
		t.Errorf("a complete sibling entry must still emit, got:\n%s", got)
	}
}

// The CLI Server (Command) table marks `args` required as firmly as
// `command`: "| `args` | string[] | Yes | Array of command-line
// arguments passed to `command`". A stdio server that takes no
// arguments is still a valid command, so the key emits as an empty
// array instead of going missing (#859), unlike `command`, whose
// absence drops the entry.
func TestEmit_MCP_StdioWithoutArgsEmitsEmptyArray(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "/usr/local/bin/my-server"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if !strings.Contains(got, `"args": []`) {
		t.Errorf("stdio entry must carry both required keys, got:\n%s", got)
	}
}

// A remote entry has no `args` row on its own table, so the empty array
// stays on the CLI Server side.
func TestEmit_MCP_RemoteNeverCarriesArgs(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "remote", Meta: map[string]any{"type": "http", "url": "https://example.test/mcp"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if strings.Contains(got, `"args"`) {
		t.Errorf("args is a CLI Server key only, got:\n%s", got)
	}
}

// Same rule on the other table: the Streamable HTTP or SSE Server (URL)
// table marks `url` required, so a remote entry carrying only `headers`
// is dropped too.
func TestEmit_MCP_RemoteWithoutURLIsSkipped(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{
			Kind: spec.KindMCP, Name: "broken-remote",
			Meta: map[string]any{"type": "http", "headers": map[string]any{"Authorization": "Bearer x"}},
		},
		{Kind: spec.KindMCP, Name: "fs", Meta: map[string]any{"command": "npx"}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	got := adaptertest.ReadFile(t, filepath.Join(dir, ".warp/.mcp.json"))
	if strings.Contains(got, "broken-remote") || strings.Contains(got, "Authorization") {
		t.Errorf("entry with no url must be skipped, got:\n%s", got)
	}
}

// An incomplete entry is dropped, not downgraded into an empty object,
// so a bundle whose every MCP spec is incomplete writes no file at all.
func TestEmit_MCP_NoFileWhenEveryEntryIsIncomplete(t *testing.T) {
	dir := testutil.TempCwd(t)

	entries := []spec.Entry{
		{Kind: spec.KindMCP, Name: "broken-stdio", Meta: map[string]any{"args": []any{"--flag"}}},
	}
	if err := New().Emit(emit.NewSession(emit.NewNotes(io.Discard)), spec.NewBundle(entries), &config.Config{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".warp/.mcp.json")); !os.IsNotExist(err) {
		t.Errorf("expected no .warp/.mcp.json when no entry is complete, err=%v", err)
	}
}
