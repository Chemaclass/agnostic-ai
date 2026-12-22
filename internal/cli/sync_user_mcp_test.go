package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const userDocsMCP = "name: docs\ncommand: docs-mcp\nargs: [--stdio]\n"

func TestSyncUser_MCPServersReachUserFiles(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	codexPath := filepath.Join(home, ".codex", "config.toml")
	codexBefore := "model = \"gpt-6-luna\"\n\n[mcp_servers.mine]\ncommand = \"mine\"\n"
	writeFile(t, codexPath, codexBefore)
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	cursorBefore := "{\n  \"mcpServers\": {\n    \"mine\": {\n      \"command\": \"mine\"\n    }\n  }\n}\n"
	writeFile(t, cursorPath, cursorBefore)

	_, warnings, err := runUserAgentTest("--only", "codex,cursor,gemini,qoder,copilot,claude")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	wantCodex := codexBefore + "\n[mcp_servers.docs]\ncommand = \"docs-mcp\"\nargs = [\"--stdio\"]\n"
	if got := readFile(t, codexPath); got != wantCodex {
		t.Errorf("config.toml = %q, want %q", got, wantCodex)
	}
	server := func(path string) map[string]any {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal([]byte(readFile(t, path)), &doc); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		servers, _ := doc["mcpServers"].(map[string]any)
		docs, _ := servers["docs"].(map[string]any)
		return docs
	}
	for _, path := range []string{
		cursorPath,
		filepath.Join(home, ".gemini", "settings.json"),
		filepath.Join(home, ".qoder", "settings.json"),
		filepath.Join(home, ".copilot", "mcp-config.json"),
	} {
		if got := server(path); got["command"] != "docs-mcp" {
			t.Errorf("%s: docs server = %v", path, got)
		}
	}
	if tools := server(filepath.Join(home, ".copilot", "mcp-config.json"))["tools"]; tools == nil {
		t.Errorf("Copilot requires a tools list on every server")
	}
	if got := server(filepath.Join(home, ".claude.json")); got["command"] != "docs-mcp" {
		t.Errorf("claude docs server = %v", got)
	}
	if _, _, err := runUserAgentTest("--only", "codex,cursor,gemini,qoder,copilot", "--check"); err != nil {
		t.Fatalf("check after sync: %v", err)
	}

	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "codex,cursor,gemini,qoder,copilot"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, warnings)
	}
	if got := readFile(t, codexPath); got != codexBefore {
		t.Errorf("removal must restore config.toml:\n%q", got)
	}
	if got := readFile(t, cursorPath); got != cursorBefore {
		t.Errorf("removal must restore mcp.json:\n%q", got)
	}
}

func TestSyncUser_MCPHandWrittenServerConflicts(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	codexPath := filepath.Join(home, ".codex", "config.toml")
	writeFile(t, codexPath, "[mcp_servers.docs]\ncommand = \"other\"\n")

	_, _, err := runUserAgentTest("--only", "codex")
	if err == nil || !strings.Contains(err.Error(), "[mcp_servers.docs]") || !strings.Contains(err.Error(), "--backup") {
		t.Fatalf("a different hand-written server must stop the run: %v", err)
	}
	writeFile(t, codexPath, "[mcp_servers.docs]\ncommand = \"docs-mcp\"\nargs = [\"--stdio\"]\n")
	_, warnings, err := runUserAgentTest("--only", "codex")
	if err != nil {
		t.Fatalf("an equal server must be adopted: %v", err)
	}
	if !strings.Contains(warnings, "adopted "+codexPath+" [mcp_servers.docs]") {
		t.Errorf("adoption must be named:\n%s", warnings)
	}
}

// Codex ignores an MCP description and roots (#2999), so a hand-written
// table that differs from the spec only there is the same server: sync
// adopts it as written, and removing the spec removes it like any
// adopted server.
func TestSyncUser_CodexAdoptsServerThatDiffersOnlyByDescription(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	codexPath := filepath.Join(home, ".codex", "config.toml")
	mine := "model = \"gpt-6-luna\"\n"
	described := mine + "\n[mcp_servers.docs]\ncommand = \"docs-mcp\"\nargs = [\"--stdio\"]\ndescription = \"Docs search\"\nroots = [{ uri = \"file:///workspace\" }]\n"
	writeFile(t, codexPath, described)

	_, warnings, err := runUserAgentTest("--only", "codex")
	if err != nil {
		t.Fatalf("a server equal but for description must be adopted: %v\n%s", err, warnings)
	}
	if !strings.Contains(warnings, "adopted "+codexPath+" [mcp_servers.docs]") {
		t.Errorf("adoption must be named:\n%s", warnings)
	}
	if got := readFile(t, codexPath); got != described {
		t.Errorf("adoption must keep config.toml as written:\n%q", got)
	}
	if _, _, err := runUserAgentTest("--only", "codex", "--check"); err != nil {
		t.Fatalf("check after adoption: %v", err)
	}

	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, warnings)
	}
	if got := readFile(t, codexPath); got != mine {
		t.Errorf("removal must take the adopted server and keep the rest:\n%q", got)
	}
}

// A described spec adds a table without the keys and says so; removing
// the spec restores config.toml byte for byte.
func TestSyncUser_CodexNotesDroppedDescriptionAndRestoresOnRemoval(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP+"description: Docs search\nroots:\n  - uri: file:///workspace\n")
	writeFile(t, filepath.Join(source, "mcps", "helper.yaml"), "name: helper\ncommand: helper-mcp\nagent-only: true\ndescription: Only for agents\n")
	codexPath := filepath.Join(home, ".codex", "config.toml")
	before := "model = \"gpt-6-luna\"\n"
	writeFile(t, codexPath, before)

	_, warnings, err := runUserAgentTest("--only", "codex")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if want := before + "\n[mcp_servers.docs]\ncommand = \"docs-mcp\"\nargs = [\"--stdio\"]\n"; readFile(t, codexPath) != want {
		t.Errorf("config.toml = %q, want %q", readFile(t, codexPath), want)
	}
	for _, field := range []string{"description", "roots"} {
		if !strings.Contains(warnings, "`"+field+"` on 1 mcp has no effect on codex") {
			t.Errorf("missing %s note:\n%s", field, warnings)
		}
	}

	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, warnings)
	}
	if got := readFile(t, codexPath); got != before {
		t.Errorf("removal must restore config.toml:\n%q", got)
	}
}

// An older sync wrote description and roots and recorded them. The table
// is still sync's own, so the next sync rewrites it without the keys.
func TestSyncUser_CodexDropsKeysAnOlderSyncWrote(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP+"description: Docs search\n")
	codexPath := filepath.Join(home, ".codex", "config.toml")
	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	current := readFile(t, codexPath)
	old := strings.Replace(current, "args = [\"--stdio\"]\n", "args = [\"--stdio\"]\ndescription = \"Docs search\"\n", 1)
	if old == current {
		t.Fatalf("docs table not found:\n%s", current)
	}
	writeFile(t, codexPath, old)
	statePath := filepath.Join(source, "state", "global.json")
	var state map[string]any
	if err := json.Unmarshal([]byte(readFile(t, statePath)), &state); err != nil {
		t.Fatal(err)
	}
	mcp, _ := state["mcp"].(map[string]any)
	codexState, _ := mcp["codex"].(map[string]any)
	docs, _ := codexState["docs"].(map[string]any)
	if docs == nil {
		t.Fatalf("no recorded docs server in state:\n%s", readFile(t, statePath))
	}
	docs["description"] = "Docs search"
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, statePath, string(data)+"\n")

	if _, _, err := runUserAgentTest("--only", "codex", "--check"); err == nil {
		t.Errorf("check must report the stale description")
	}
	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync after upgrade: %v\n%s", err, warnings)
	}
	if got := readFile(t, codexPath); got != current {
		t.Errorf("sync must drop the stale key:\n%q\nwant\n%q", got, current)
	}
}

// A key added by hand to a table sync owns is the user's edit: a later
// spec change stops on it instead of dropping it.
func TestSyncUser_CodexHandEditInOwnedTableConflictsOnSpecChange(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	codexPath := filepath.Join(home, ".codex", "config.toml")
	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	edited := strings.Replace(readFile(t, codexPath), "args = [\"--stdio\"]\n", "args = [\"--stdio\"]\ndescription = \"my note\"\n", 1)
	writeFile(t, codexPath, edited)
	if _, warnings, err := runUserAgentTest("--only", "codex"); err != nil {
		t.Fatalf("an unchanged spec must leave the edit alone: %v\n%s", err, warnings)
	}
	if got := readFile(t, codexPath); got != edited {
		t.Errorf("unchanged spec rewrote the edited table:\n%q", got)
	}

	writeFile(t, spec, "name: docs\ncommand: docs-mcp\nargs: [--stdio, --verbose]\n")
	_, _, err := runUserAgentTest("--only", "codex")
	if err == nil || !strings.Contains(err.Error(), "was written outside agnostic-ai and differs") {
		t.Fatalf("a spec change must stop on the hand edit: %v", err)
	}
	if got := readFile(t, codexPath); got != edited {
		t.Errorf("the hand edit must survive:\n%q", got)
	}
}

func TestEditTOMLTables_ReplacesSubtablesInPlace(t *testing.T) {
	in := "[mcp_servers.docs]\ncommand = \"old\"\n\n[mcp_servers.docs.env]\nA = \"1\"\n\n[tui]\ntheme = \"dark\"\n"
	got, err := textedit.EditTOMLTables("c.toml", []byte(in), "mcp_servers", []string{"docs"}, map[string]string{"docs": "[mcp_servers.docs]\ncommand = \"new\"\n"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "[mcp_servers.docs]\ncommand = \"new\"\n\n[tui]\ntheme = \"dark\"\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSyncUser_MCPKeepsPrivateFileMode(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".cursor", "mcp.json")
	writeFile(t, path, "{}\n")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSyncUser_RemovingSymlinkedFileRemovesItsTarget(t *testing.T) {
	home, source := userAgentTestHome(t)
	instructions := filepath.Join(source, "AGNOSTIC_AI.md")
	writeFile(t, instructions, "Be brief.\n")
	real := filepath.Join(home, "dotfiles", "CLAUDE.md")
	writeFile(t, real, "")
	link := filepath.Join(home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, warnings, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if err := os.Remove(instructions); err != nil {
		t.Fatal(err)
	}
	_, warnings, err := runUserAgentTest("--only", "claude")
	if err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, warnings)
	}
	for _, path := range []string{real, link} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s must be gone: %v", path, err)
		}
	}
	if !strings.Contains(warnings, "removed ") || !strings.Contains(warnings, filepath.Join("dotfiles", "CLAUDE.md")+" and its symlink "+link) {
		t.Errorf("the removal must be named:\n%s", warnings)
	}
}

func TestSyncUser_ClaudeMCPKeepsAppState(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	path := filepath.Join(home, ".claude.json")
	before := "{\n  \"userID\": \"abc\",\n  \"projects\": {\n    \"/src\": {\"hasTrustDialogAccepted\": true}\n  },\n  \"mcpServers\": {\n    \"mine\": {\"type\": \"stdio\", \"command\": \"mine\"}\n  }\n}\n"
	writeFile(t, path, before)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, w, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	got := readFile(t, path)
	if !strings.HasPrefix(got, "{\n  \"userID\": \"abc\",\n  \"projects\": {\n    \"/src\": {\"hasTrustDialogAccepted\": true}\n  },") || !strings.Contains(got, `"docs": {`) {
		t.Errorf(".claude.json:\n%s", got)
	}
	if info, err := os.Stat(path); err == nil && runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, w, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("removal must restore .claude.json:\n%s", got)
	}
}

func syncThenDropDocsMCP(t *testing.T, target, spec, path string) (added, after string) {
	t.Helper()
	writeFile(t, spec, userDocsMCP)
	if _, w, err := runUserAgentTest("--only", target); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if _, w, err := runUserAgentTest("--only", target, "--check"); err != nil {
		t.Fatalf("check after sync: %v\n%s", err, w)
	}
	added = readFile(t, path)
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if _, w, err := runUserAgentTest("--only", target); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, w)
	}
	if _, w, err := runUserAgentTest("--only", target, "--check"); err != nil {
		t.Fatalf("check after removal: %v\n%s", err, w)
	}
	return added, readFile(t, path)
}

func TestSyncUser_MCPAddThenRemoveRestoresTheServerMap(t *testing.T) {
	cases := []struct{ name, original string }{
		{"empty map", "{ \"account\": \"x\",\n\"mcpServers\": {} }\n"},
		{"empty map alone", "{\"mcpServers\":{}}"},
		{"empty map before other keys", "{\n  \"mcpServers\": {},\n  \"account\": \"x\"\n}\n"},
		{"spaced empty map", "{\n  \"mcpServers\": { }\n}\n"},
		{"empty map over two lines", "{\n  \"mcpServers\": {\n  }\n}\n"},
		{"empty map over two lines with CRLF", "{\r\n  \"mcpServers\": {\r\n  }\r\n}\r\n"},
		{"empty map over three lines", "{\n  \"mcpServers\": {\n\n  }\n}\n"},
		{"map with a server", "{\n  \"mcpServers\": {\n    \"mine\": {\"command\": \"mine\"}\n  }\n}\n"},
		{"no map", "{ \"account\": \"x\" }\n"},
		{"empty document", "{}\n"},
	}
	for _, target := range []struct{ name, path string }{
		{"claude", ".claude.json"},
		{"cursor", ".cursor/mcp.json"},
		{"gemini", ".gemini/settings.json"},
		{"pi", ".pi/agent/mcp.json"},
		{"junie", ".junie/mcp/mcp.json"},
	} {
		for _, tc := range cases {
			t.Run(target.name+"/"+tc.name, func(t *testing.T) {
				home, source := userAgentTestHome(t)
				path := filepath.Join(home, filepath.FromSlash(target.path))
				writeFile(t, path, tc.original)
				added, after := syncThenDropDocsMCP(t, target.name, filepath.Join(source, "mcps", "docs.yaml"), path)
				if !strings.Contains(added, "docs-mcp") {
					t.Fatalf("the server must land:\n%s", added)
				}
				if after != tc.original {
					t.Errorf("add then remove must restore the original bytes\nwant: %q\ngot:  %q\nafter add:\n%s", tc.original, after, added)
				}
			})
		}
	}
}

func TestSyncUser_MCPServerMapRecordSurvivesLaterSyncs(t *testing.T) {
	const original = "{ \"account\": \"x\",\n\"mcpServers\": { } }\n"
	other := "name: other\ncommand: other-mcp\n"
	for _, tc := range []struct {
		name  string
		steps func(t *testing.T, docs, spare string)
	}{
		{"a second server and a partial removal", func(t *testing.T, docs, spare string) {
			t.Helper()
			writeFile(t, spare, other)
			syncUserOnly(t, "claude")
			if err := os.Remove(docs); err != nil {
				t.Fatal(err)
			}
			syncUserOnly(t, "claude")
		}},
		{"one server swapped for another", func(t *testing.T, docs, spare string) {
			t.Helper()
			writeFile(t, spare, other)
			if err := os.Remove(docs); err != nil {
				t.Fatal(err)
			}
			syncUserOnly(t, "claude")
		}},
		{"a sync of another target", func(t *testing.T, _, _ string) {
			t.Helper()
			syncUserOnly(t, "cursor")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			path := filepath.Join(home, ".claude.json")
			writeFile(t, path, original)
			docs, spare := filepath.Join(source, "mcps", "docs.yaml"), filepath.Join(source, "mcps", "other.yaml")
			writeFile(t, docs, userDocsMCP)
			syncUserOnly(t, "claude")
			tc.steps(t, docs, spare)
			for _, spec := range []string{docs, spare} {
				if err := os.Remove(spec); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			syncUserOnly(t, "claude")
			if got := readFile(t, path); got != original {
				t.Errorf("removal must restore the original bytes: %q, want %q", got, original)
			}
		})
	}
}

func TestSyncUser_MCPServerMapStaysInTheFileAMovedRootLeaves(t *testing.T) {
	home, source := userAgentTestHome(t)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	oldPath := filepath.Join(home, ".claude.json")
	original := "{ \"mcpServers\": {} }\n"
	writeFile(t, oldPath, original)
	syncUserOnly(t, "claude")

	dir := filepath.Join(home, "claude-config")
	newPath := filepath.Join(dir, ".claude.json")
	writeFile(t, newPath, "{ \"account\": \"x\" }\n")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	syncUserOnly(t, "claude")
	if got := readFile(t, oldPath); got != original {
		t.Errorf("the old file must hold its original bytes: %q, want %q", got, original)
	}
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	syncUserOnly(t, "claude")
	if got, want := readFile(t, newPath), "{ \"account\": \"x\" }\n"; got != want {
		t.Errorf("the map sync created in the new file must go: %q, want %q", got, want)
	}
}

func TestSyncUser_MCPServerMapFromAnOlderStateIsRemovedOnceEmpty(t *testing.T) {
	for _, first := range []string{"", "cursor", "claude"} {
		t.Run("first="+first, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			path := filepath.Join(home, ".claude.json")
			writeFile(t, path, "{ \"account\": \"x\",\n\"mcpServers\": {} }\n")
			spec := filepath.Join(source, "mcps", "docs.yaml")
			writeFile(t, spec, userDocsMCP)
			syncUserOnly(t, "claude")
			statePath := filepath.Join(source, "state", "global.json")
			var state map[string]any
			if err := json.Unmarshal([]byte(readFile(t, statePath)), &state); err != nil {
				t.Fatal(err)
			}
			if _, ok := state["mcpUserMaps"]; !ok {
				t.Fatalf("no recorded server map in state:\n%s", readFile(t, statePath))
			}
			delete(state, "mcpUserMaps")
			state["version"] = 12
			data, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, statePath, string(data))

			if first != "" {
				syncUserOnly(t, first)
			}
			if err := os.Remove(spec); err != nil {
				t.Fatal(err)
			}
			syncUserOnly(t, "claude")
			if got, want := readFile(t, path), "{ \"account\": \"x\" }\n"; got != want {
				t.Errorf("without a record the empty map goes, as before: %q, want %q", got, want)
			}
		})
	}
}

func TestSyncUser_MCPServerMapStaysWhenItsAdoptedServerGoes(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".claude.json")
	writeFile(t, path, "{ \"mcpServers\": {\"docs\": {\"command\": \"docs-mcp\", \"args\": [\"--stdio\"]}} }\n")
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	syncUserOnly(t, "claude")
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	syncUserOnly(t, "claude")
	if got, want := readFile(t, path), "{ \"mcpServers\": {} }\n"; got != want {
		t.Errorf("the map the user wrote must stay: %q, want %q", got, want)
	}
}

func TestSyncUser_MCPServerMapFollowsTheLineEndingOfARewrittenFile(t *testing.T) {
	lf := "{\n  \"mcpServers\": {\n  }\n}\n"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	for _, tc := range []struct{ name, original, rewrittenFrom, rewrittenTo, want string }{
		{"CRLF to LF", crlf, "\r\n", "\n", lf},
		{"LF to CRLF", lf, "\n", "\r\n", crlf},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			path := filepath.Join(home, ".cursor", "mcp.json")
			writeFile(t, path, tc.original)
			spec := filepath.Join(source, "mcps", "docs.yaml")
			writeFile(t, spec, userDocsMCP)
			syncUserOnly(t, "cursor")
			writeFile(t, path, strings.ReplaceAll(readFile(t, path), tc.rewrittenFrom, tc.rewrittenTo))
			if _, w, err := runUserAgentTest("--only", "cursor", "--check"); err != nil {
				t.Fatalf("a new line ending is not drift: %v\n%s", err, w)
			}
			if err := os.Remove(spec); err != nil {
				t.Fatal(err)
			}
			syncUserOnly(t, "cursor")
			if got := readFile(t, path); got != tc.want {
				t.Errorf("the map must take the file's line ending: %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSyncUser_MCPStateKeepsServerMapContentOut(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".claude.json")
	original := "{\n  \"mcpServers\": {\n    // \"mine\": {\"env\": {\"TOKEN\": \"s3cret\"}}\n  }\n}\n"
	writeFile(t, path, original)
	spec := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, spec, userDocsMCP)
	syncUserOnly(t, "claude")
	if state := readFile(t, filepath.Join(source, "state", "global.json")); strings.Contains(state, "s3cret") {
		t.Errorf("the state copies a comment from the user's file:\n%s", state)
	}
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	syncUserOnly(t, "claude")
	if got := readFile(t, path); got != original {
		t.Errorf("removal must restore the original bytes: %q, want %q", got, original)
	}
}

func TestSyncUser_ClaudeMCPFollowsConfigDir(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	dir := filepath.Join(home, "claude-config")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if _, w, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if got := readFile(t, filepath.Join(dir, ".claude.json")); !strings.Contains(got, "docs-mcp") {
		t.Errorf("config dir .claude.json:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude.json")); !os.IsNotExist(err) {
		t.Errorf("~/.claude.json must not be written: %v", err)
	}
}

func TestSyncUser_ClaudeMCPCreatesPrivateFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	if _, w, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	info, err := os.Stat(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSyncUser_DisabledMCPStaysOutOfUserFiles(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP+"disabled: true\n")
	_, warnings, err := runUserAgentTest("--only", "claude,cursor,copilot")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	for _, rel := range []string{".claude.json", ".cursor/mcp.json", ".copilot/mcp-config.json"} {
		if data, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(rel))); err == nil && strings.Contains(string(data), "docs") {
			t.Errorf("%s holds a disabled server:\n%s", rel, data)
		}
	}
	if !strings.Contains(warnings, "disabled") {
		t.Errorf("the dropped server must be noted:\n%s", warnings)
	}
}

func TestSyncUser_MCPMovesWithConfigRoot(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	oldPath := filepath.Join(home, ".claude.json")
	writeFile(t, oldPath, "{\n  \"userID\": \"abc\"\n}\n")
	if _, w, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	dir := filepath.Join(home, "claude-config")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if _, w, err := runUserAgentTest("--only", "claude"); err != nil {
		t.Fatalf("sync after move: %v\n%s", err, w)
	}
	if got := readFile(t, oldPath); got != "{\n  \"userID\": \"abc\"\n}\n" {
		t.Errorf("the old file must lose the server:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dir, ".claude.json")); !strings.Contains(got, "docs-mcp") {
		t.Errorf("the new file must get it:\n%s", got)
	}
}

func TestApplyUserChanges_StopsWhenFileChangedSincePlan(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".claude.json")
	writeFile(t, path, "{\"a\": 2}\n")
	w := userWrite{path: path, data: []byte("{\"a\": 1, \"b\": 1}\n"), mode: 0o600, planned: &diskSnapshot{data: []byte("{\"a\": 1}\n")}}
	if _, err := applyUserChanges([]userWrite{w}, nil, false, nil); err == nil || !strings.Contains(err.Error(), "changed while sync ran") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, path); got != "{\"a\": 2}\n" {
		t.Errorf("the tool's write must survive: %q", got)
	}
}

func TestApplyUserChanges_BackupKeepsSourceMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".claude.json")
	writeFile(t, path, "{}\n")
	writeFile(t, path+".bak", "old\n")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	w := userWrite{path: path, data: []byte("{\"a\": 1}\n"), mode: 0o600}
	if _, err := applyUserChanges([]userWrite{w}, nil, true, nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf(".bak mode = %v, want 0600", info.Mode().Perm())
	}
}

// No maintained OpenHands product reads ~/.openhands/mcp.json (#2576):
// Agent Canvas, Cloud, and the SDK keep MCP servers in their settings.
func TestSyncUser_OpenHandsMCPWritesNoUserFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	_, w, err := runUserAgentTest("--only", "openhands")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if _, err := os.Stat(filepath.Join(home, ".openhands", "mcp.json")); !os.IsNotExist(err) {
		t.Errorf("sync wrote ~/.openhands/mcp.json: %v", err)
	}
	if !strings.Contains(w, "openhands:") || !strings.Contains(w, "Customize > MCP Servers") || !strings.Contains(w, "docs") {
		t.Errorf("want a note naming docs and Customize > MCP Servers, got:\n%s", w)
	}
}

// syncOpenHandsMCPAsBefore runs one sync --scope user the way releases
// before #2576 did, when sync wrote ~/.openhands/mcp.json.
func syncOpenHandsMCPAsBefore(t *testing.T) {
	t.Helper()
	current := userTargets["openhands"]
	earlier := current
	earlier.mcp.retired = ""
	userTargets["openhands"] = earlier
	defer func() { userTargets["openhands"] = current }()
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync as before: %v\n%s", err, w)
	}
}

func TestSyncUser_OpenHandsRemovesTheUserFileAnEarlierSyncCreated(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".openhands", "mcp.json")
	syncOpenHandsMCPAsBefore(t)
	if !strings.Contains(readFile(t, path), "docs-mcp") {
		t.Fatal("the earlier sync did not write docs")
	}
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("sync left the mcp.json it created: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "openhands", "--check"); err != nil {
		t.Errorf("check after cleanup: %v\n%s", err, w)
	}
}

func TestSyncUser_OpenHandsRestoresAUserFileAnEarlierSyncEdited(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".openhands", "mcp.json")
	before := "{\n  \"mcpServers\": {\n    \"web\": {\"url\": \"https://x.test/sse\"}\n  }\n}\n"
	writeFile(t, path, before)
	syncOpenHandsMCPAsBefore(t)
	if !strings.Contains(readFile(t, path), "docs-mcp") {
		t.Fatal("the earlier sync did not write docs")
	}
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("mcp.json = %q, want the original bytes %q", got, before)
	}
}

// `openhands mcp add` rewrites the whole file with every fastmcp field,
// nulls and `enabled` included; the cleanup still takes only the server
// sync wrote.
func TestSyncUser_OpenHandsCleanupSurvivesTheCLIRewrite(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	syncOpenHandsMCPAsBefore(t)
	path := filepath.Join(home, ".openhands", "mcp.json")
	writeFile(t, path, `{
  "mcpServers": {
    "docs": {"args": ["--stdio"], "authentication": null, "command": "docs-mcp", "cwd": null, "description": null, "enabled": true, "env": {}, "icon": null, "keep_alive": null, "timeout": null, "transport": "stdio", "type": null},
    "web": {"url": "https://x.test/sse", "enabled": true, "headers": {}}
  }
}
`)
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); strings.Contains(got, "docs-mcp") || !strings.Contains(got, "x.test") {
		t.Errorf("cleanup must take only the synced server:\n%s", got)
	}
}

func TestSyncUser_OpenHandsCleanupFollowsPersistenceDir(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	dir := filepath.Join(home, "oh")
	t.Setenv("OPENHANDS_PERSISTENCE_DIR", dir)
	syncOpenHandsMCPAsBefore(t)
	path := filepath.Join(dir, "mcp.json")
	if !strings.Contains(readFile(t, path), "docs-mcp") {
		t.Fatal("the earlier sync did not write docs")
	}
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("sync left $OPENHANDS_PERSISTENCE_DIR/mcp.json: %v", err)
	}
}

// A hand-written server an earlier sync adopted because it matched a spec
// is recorded as sync's own, so the cleanup takes it; --backup keeps the
// file as it was.
func TestSyncUser_OpenHandsCleanupRemovesAnAdoptedServerAndBackupKeepsIt(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".openhands", "mcp.json")
	adopted := "{\"mcpServers\": {\"docs\": {\"command\": \"docs-mcp\", \"args\": [\"--stdio\"]}, \"web\": {\"url\": \"https://x.test/sse\"}}}\n"
	writeFile(t, path, adopted)
	syncOpenHandsMCPAsBefore(t)
	if got := readFile(t, path); got != adopted {
		t.Fatalf("the earlier sync changed the adopted file:\n%s", got)
	}
	if _, w, err := runUserAgentTest("--only", "openhands", "--backup"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); strings.Contains(got, "docs-mcp") || !strings.Contains(got, "x.test") {
		t.Errorf("cleanup must take the adopted server and keep web:\n%s", got)
	}
	if got := readFile(t, path+".bak"); got != adopted {
		t.Errorf("mcp.json.bak = %q, want %q", got, adopted)
	}
}

// A user's own mcp.json, which no sync wrote, stays byte for byte.
func TestSyncUser_OpenHandsLeavesAHandWrittenUserFile(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".openhands", "mcp.json")
	body := "{\"mcpServers\": {\"docs\": {\"command\": \"docs-mcp\", \"args\": [\"--stdio\"]}}}\n"
	writeFile(t, path, body)
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != body {
		t.Errorf("mcp.json changed:\n%s", got)
	}
}

func TestImportUser_OpenHandsCLIShapesRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".openhands", "mcp.json")
	body := `{"mcpServers": {"s": {"url": "https://x.test/sse", "transport": "sse"}, "p": {"command": "py", "args": ["-m", "t"], "transport": "stdio"}, "u": {"url": "https://x.test/mcp"}, "h": {"url": "https://x.test/mcp", "transport": "http", "headers": {"A": "b"}}}}` + "\n"
	writeFile(t, path, body)
	_, warnings, err := runImportUserTest("openhands")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, name := range []string{"s", "p", "u", "h"} {
		if _, err := os.Stat(filepath.Join(source, "mcps", name+".yaml")); err != nil {
			t.Errorf("%s not imported: %v\n%s", name, err, warnings)
		}
	}
	if _, w, err := runUserAgentTest("--only", "openhands"); err != nil {
		t.Fatalf("sync after import: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != body {
		t.Errorf("mcp.json changed after import:\n%s", got)
	}
}

func TestSyncUser_AugmentUserSettingsGetHooksMCPAndKeys(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	writeFile(t, filepath.Join(source, "mcps", "local.yaml"), "command: example-mcp\ncwd: ${WORKSPACE:-/workspace}\n")
	writeFile(t, filepath.Join(source, "mcps", "inactive.yaml"), "command: example-mcp\ndisabled: true\n")
	writeFile(t, filepath.Join(source, "hooks", "start.yaml"), "event: SessionStart\nmatcher: ignored\ncommand: ~/bin/start.sh\ntimeout: 5\n")
	writeFile(t, filepath.Join(source, "hooks", "edit.yaml"), "event: PostToolUse\nmatcher: str-replace-editor\ncommand: ~/bin/fmt.sh\n")
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), "x-augment:\n  shell: zsh\n")
	path := filepath.Join(home, ".augment", "settings.json")
	writeFile(t, path, "{\n  \"indexing\": true\n}\n")

	_, warnings, err := runUserAgentTest("--only", "augment")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, path)), &doc); err != nil {
		t.Fatal(err)
	}
	hooks, _ := doc["hooks"].(map[string]any)
	start, _ := hooks["SessionStart"].([]any)
	edit, _ := hooks["PostToolUse"].([]any)
	if len(start) != 1 || len(edit) != 1 {
		t.Fatalf("hooks = %v", hooks)
	}
	startGroup := start[0].(map[string]any)
	if _, has := startGroup["matcher"]; has {
		t.Errorf("a session event takes no matcher: %v", startGroup)
	}
	handler := startGroup["hooks"].([]any)[0].(map[string]any)
	if handler["timeout"] != float64(5000) || handler["command"] != "~/bin/start.sh" {
		t.Errorf("handler = %v", handler)
	}
	if edit[0].(map[string]any)["matcher"] != "str-replace-editor" {
		t.Errorf("tool hook = %v", edit[0])
	}
	servers, _ := doc["mcpServers"].(map[string]any)
	local, _ := servers["local"].(map[string]any)
	if local["cwd"] != "${WORKSPACE:-/workspace}" || servers["inactive"] != nil {
		t.Errorf("Auggie home MCP servers = %v", servers)
	}
	if servers["docs"] == nil || doc["shell"] != "zsh" || doc["indexing"] != true {
		t.Errorf("settings.json = %v", doc)
	}
	if _, _, err := runUserAgentTest("--only", "augment", "--check"); err != nil {
		t.Fatalf("check: %v", err)
	}

	for _, dir := range []string{"mcps", "hooks", "settings"} {
		if err := os.RemoveAll(filepath.Join(source, dir)); err != nil {
			t.Fatal(err)
		}
	}
	if _, w, err := runUserAgentTest("--only", "augment"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != "{\n  \"indexing\": true\n}\n" {
		t.Errorf("removal must restore settings.json:\n%s", got)
	}
}

func TestSyncUser_AugmentUserSettingsGetDefaultModelAndEffort(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "settings", "d.yaml"), "model: sonnet-4\neffort: high\n")
	path := filepath.Join(home, ".augment", "settings.json")
	original := "{\n  \"indexing\": true\n}\n"
	writeFile(t, path, original)

	if _, w, err := runUserAgentTest("--only", "augment"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(readFile(t, path)), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["defaultModel"] != "sonnet-4" || doc["defaultThinkingLevel"] != "high" || doc["indexing"] != true {
		t.Errorf("settings.json = %v", doc)
	}
	if _, _, err := runUserAgentTest("--only", "augment", "--check"); err != nil {
		t.Fatalf("check: %v", err)
	}

	if err := os.RemoveAll(filepath.Join(source, "settings")); err != nil {
		t.Fatal(err)
	}
	if _, w, err := runUserAgentTest("--only", "augment"); err != nil {
		t.Fatalf("sync after removal: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("removal must restore settings.json:\n%s", got)
	}
}

func TestSyncUser_AugmentAdoptsEmptyMatcherSessionHook(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "hooks", "start.yaml"), "event: SessionStart\ncommand: ~/s.sh\n")
	path := filepath.Join(home, ".augment", "settings.json")
	existing := `{"hooks":{"SessionStart":[{"matcher":"","hooks":[{"type":"command","command":"~/s.sh"}]}]}}` + "\n"
	writeFile(t, path, existing)
	if _, w, err := runUserAgentTest("--only", "augment"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != existing {
		t.Errorf("the hand-written hook must stay as written:\n%s", got)
	}
}

func TestSyncUser_WarpMCPPreservesUserServersAndRemovesOwnedEntries(t *testing.T) {
	home, source := userAgentTestHome(t)
	stdio := filepath.Join(source, "mcps", "docs.yaml")
	remote := filepath.Join(source, "mcps", "api.yaml")
	writeFile(t, stdio, userDocsMCP+"cwd: /src\nenv:\n  DEBUG: !literal true\n")
	writeFile(t, remote, "name: api\ntype: http\nurl: https://api.test/mcp\nheaders:\n  X-Test: !literal example\n")
	path := filepath.Join(home, ".warp", ".mcp.json")
	before := "{\n  \"mcpServers\": {\n    \"mine\": {\"command\": \"mine\", \"args\": []}\n  }\n}\n"
	writeFile(t, path, before)
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	got := readFile(t, path)
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	docs, api := doc["mcpServers"]["docs"], doc["mcpServers"]["api"]
	if docs["command"] != "docs-mcp" || docs["working_directory"] != "/src" || docs["args"] == nil || docs["env"] == nil || docs["type"] != nil || docs["cwd"] != nil {
		t.Errorf("stdio = %v", docs)
	}
	if api["url"] != "https://api.test/mcp" || api["headers"] == nil || api["type"] != nil || api["working_directory"] != nil {
		t.Errorf("remote = %v", api)
	}
	if doc["mcpServers"]["mine"]["command"] != "mine" {
		t.Errorf("user server changed: %s", got)
	}
	if _, _, err := runUserAgentTest("--only", "warp", "--check"); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("second sync: %v\n%s", err, w)
	}
	if next := readFile(t, path); next != got {
		t.Errorf("second sync changed output: %s", next)
	}
	for _, p := range []string{stdio, remote} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("remove: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("removal changed user file: %s", got)
	}
}

func TestSyncUser_WarpMCPConflictsAndAdoptsEqualServer(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".warp", ".mcp.json")
	before := `{ "mcpServers": {"docs": {"command": "other", "args": []}} }` + "\n"
	writeFile(t, path, before)
	if _, _, err := runUserAgentTest("--only", "warp"); err == nil || !strings.Contains(err.Error(), "mcpServers.docs") || !strings.Contains(err.Error(), "--backup") {
		t.Fatalf("expected conflict: %v", err)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("conflict changed file: %s", got)
	}
	equal := `{ "mcpServers": {"docs": {"command": "docs-mcp", "args": ["--stdio"]}} }` + "\n"
	writeFile(t, path, equal)
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("adopt: %v\n%s", err, w)
	} else if !strings.Contains(w, "adopted "+path) {
		t.Errorf("adoption not named: %s", w)
	}
}

func TestSyncUser_WarpMCPPreviewAndTargetFilters(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	writeFile(t, filepath.Join(source, "mcps", "other.yaml"), "name: other\ncommand: other\ntargets: [codex]\n")
	path := filepath.Join(home, ".warp", ".mcp.json")
	out, w, err := runUserAgentTest("--only", "warp", "--dry-run")
	if err != nil {
		t.Fatalf("preview: %v\n%s", err, w)
	}
	if !strings.Contains(out, "dry-run: write "+path) {
		t.Errorf("preview missing file: %s", out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("preview wrote file: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("cursor sync: %v\n%s", err, w)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("excluded target wrote file: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("warp sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); strings.Contains(got, "other") || !strings.Contains(got, "docs-mcp") {
		t.Errorf("target filtering: %s", got)
	}
}

func TestSyncUser_WarpDisabledMCPIsNotStartedUserly(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP+"disabled: true\n")
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	} else if !strings.Contains(w, "disabled") {
		t.Errorf("disabled warning missing: %s", w)
	}
	if got, err := os.ReadFile(filepath.Join(home, ".warp", ".mcp.json")); err == nil && strings.Contains(string(got), "docs") {
		t.Errorf("disabled server emitted: %s", got)
	}
}

func TestImportUser_WarpMCPRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".warp", ".mcp.json")
	before := `{ "mcpServers": {"docs": {"command": "docs-mcp", "args": [], "working_directory": "/src"}, "api": {"url": "https://api.test/mcp"}} }` + "\n"
	writeFile(t, path, before)
	if _, w, err := runImportUserTest("warp"); err != nil {
		t.Fatalf("import: %v\n%s", err, w)
	}
	if got := readFile(t, filepath.Join(source, "mcps", "docs.yaml")); !strings.Contains(got, "cwd: /src") || strings.Contains(got, "working_directory") {
		t.Errorf("stdio import: %s", got)
	}
	if _, w, err := runUserAgentTest("--only", "warp"); err != nil {
		t.Fatalf("sync after import: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("round trip changed file: %s", got)
	}
	if _, _, err := runUserAgentTest("--only", "warp", "--check"); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func TestSyncUser_AntigravityMCPPreservesUserServersAndRemovesOwnedEntries(t *testing.T) {
	home, source := userAgentTestHome(t)
	stdio := filepath.Join(source, "mcps", "docs.yaml")
	remote := filepath.Join(source, "mcps", "api.yaml")
	writeFile(t, stdio, userDocsMCP+"cwd: /src\nenv:\n  DEBUG: !literal true\n")
	writeFile(t, remote, "name: api\ntype: http\nurl: https://api.test/mcp\nheaders:\n  X-Test: !literal example\n")
	path := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	before := "{\n  \"mcpServers\": {\n    \"mine\": {\"command\": \"mine\", \"args\": []}\n  }\n}\n"
	writeFile(t, path, before)
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	got := readFile(t, path)
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	docs, api := doc["mcpServers"]["docs"], doc["mcpServers"]["api"]
	if docs["command"] != "docs-mcp" || docs["cwd"] != "/src" || docs["args"] == nil || docs["env"] == nil || docs["type"] != nil || docs["working_directory"] != nil {
		t.Errorf("stdio = %v", docs)
	}
	if api["serverUrl"] != "https://api.test/mcp" || api["headers"] == nil || api["type"] != nil || api["cwd"] != nil {
		t.Errorf("remote = %v", api)
	}
	if doc["mcpServers"]["mine"]["command"] != "mine" {
		t.Errorf("user server changed: %s", got)
	}
	if _, _, err := runUserAgentTest("--only", "antigravity", "--check"); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("second sync: %v\n%s", err, w)
	}
	if next := readFile(t, path); next != got {
		t.Errorf("second sync changed output: %s", next)
	}
	for _, p := range []string{stdio, remote} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("remove: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("removal changed user file: %s", got)
	}
}

func TestSyncUser_AntigravityMCPConflictsAndAdoptsEqualServer(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	path := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	before := `{ "mcpServers": {"docs": {"command": "other", "args": []}} }` + "\n"
	writeFile(t, path, before)
	if _, _, err := runUserAgentTest("--only", "antigravity"); err == nil || !strings.Contains(err.Error(), "mcpServers.docs") || !strings.Contains(err.Error(), "--backup") {
		t.Fatalf("expected conflict: %v", err)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("conflict changed file: %s", got)
	}
	equal := `{ "mcpServers": {"docs": {"command": "docs-mcp", "args": ["--stdio"]}} }` + "\n"
	writeFile(t, path, equal)
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("adopt: %v\n%s", err, w)
	} else if !strings.Contains(w, "adopted "+path) {
		t.Errorf("adoption not named: %s", w)
	}
}

func TestSyncUser_AntigravityMCPPreviewAndTargetFilters(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP)
	writeFile(t, filepath.Join(source, "mcps", "other.yaml"), "name: other\ncommand: other\ntargets: [codex]\n")
	path := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	out, w, err := runUserAgentTest("--only", "antigravity", "--dry-run")
	if err != nil {
		t.Fatalf("preview: %v\n%s", err, w)
	}
	if !strings.Contains(out, "dry-run: write "+path) {
		t.Errorf("preview missing file: %s", out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("preview wrote file: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("cursor sync: %v\n%s", err, w)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("excluded target wrote file: %v", err)
	}
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("antigravity sync: %v\n%s", err, w)
	}
	if got := readFile(t, path); strings.Contains(got, "other") || !strings.Contains(got, "docs-mcp") {
		t.Errorf("target filtering: %s", got)
	}
}

func TestSyncUser_AntigravityDisabledMCPKeepsNativeDisableFlag(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "docs.yaml"), userDocsMCP+"disabled: true\n")
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("sync: %v\n%s", err, w)
	}
	path := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(readFile(t, path)), &doc); err != nil {
		t.Fatal(err)
	}
	if server := doc["mcpServers"]["docs"]; server["disabled"] != true || server["command"] != "docs-mcp" {
		t.Errorf("disabled server = %v", server)
	}
}

func TestImportUser_AntigravityMCPRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	before := `{ "mcpServers": {"docs": {"command": "docs-mcp", "args": [], "cwd": "/src", "disabled": false}, "api": {"serverUrl": "https://api.test/mcp", "authProviderType": "google_credentials"}} }` + "\n"
	writeFile(t, path, before)
	if _, w, err := runImportUserTest("antigravity"); err != nil {
		t.Fatalf("import: %v\n%s", err, w)
	}
	if got := readFile(t, filepath.Join(source, "mcps", "docs.yaml")); !strings.Contains(got, "cwd: /src") || strings.Contains(got, "serverUrl") {
		t.Errorf("stdio import: %s", got)
	}
	if got := readFile(t, filepath.Join(source, "mcps", "api.yaml")); !strings.Contains(got, "url: https://api.test/mcp") || !strings.Contains(got, "authProviderType: google_credentials") || !strings.Contains(got, "x-antigravity:") || strings.Contains(got, "serverUrl") {
		t.Errorf("remote import: %s", got)
	}
	if _, w, err := runUserAgentTest("--only", "antigravity"); err != nil {
		t.Fatalf("sync after import: %v\n%s", err, w)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("round trip changed file: %s", got)
	}
	if _, _, err := runUserAgentTest("--only", "antigravity", "--check"); err != nil {
		t.Fatalf("check: %v", err)
	}
}

func TestSyncUser_AugmentSkipsAnEventAuggieNeverFires(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "hooks", "prompt.yaml"), "event: UserPromptSubmit\ncommand: ~/bin/prompt.sh\n")
	writeFile(t, filepath.Join(source, "hooks", "start.yaml"), "event: SessionStart\ncommand: ~/bin/start.sh\n")
	path := filepath.Join(home, ".augment", "settings.json")

	_, warnings, err := runUserAgentTest("--only", "augment")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	got := readFile(t, path)
	if strings.Contains(got, "UserPromptSubmit") || !strings.Contains(got, "SessionStart") {
		t.Errorf("settings.json = %s", got)
	}
	if !strings.Contains(warnings, "x-augment") {
		t.Errorf("no note names the event to use:\n%s", warnings)
	}
}
