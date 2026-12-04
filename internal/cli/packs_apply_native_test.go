package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPackApplyNativeJSON_AddAndRemovePreserveOriginalBytes(t *testing.T) {
	entry := packApplyMCP{path: ".cursor/mcp.json", container: "mcpServers", name: "docs.preview",
		value: json.RawMessage(`{"command":"fixture-program","args":["show"]}`)}
	for _, fixture := range []struct {
		name, before string
		container    bool
	}{
		{"compact parent", `{"mcpServers": { }}`, true},
		{"empty multiline parent", "{\r\n  \"mcpServers\": {\r\n  }\r\n}", true},
		{"comment-only parent", "{\n  \"mcpServers\": {\n    // keep the note\n  }\n}", true},
		{"commented native servers", "\xef\xbb\xbf{\r\n  \"mcpServers\": {\r\n    \"other\": { \"command\": \"fixture-other\" }, // keep\r\n  },\r\n  \"project_extra\": true\r\n}", true},
		{"new parent beside existing root key", `{"project_extra":  true}`, false},
		{"new parent in empty multiline root", "{\r\n}", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			before := []byte(fixture.before)
			if exists, err := packApplyMCPContainerExists(before, entry); err != nil || exists != fixture.container {
				t.Fatalf("container = %v, %v, want %v", exists, err, fixture.container)
			}
			after, err := editPackApplyMCP(before, entry, false)
			if err != nil {
				t.Fatal(err)
			}
			if got, present, err := readPackApplyMCP(after, entry); err != nil || !present || string(got) != `{"args":["show"],"command":"fixture-program"}` {
				t.Errorf("native value = %s, %v, %v", got, present, err)
			}
			undone, err := editPackApplyMCP(after, entry, true)
			if err != nil {
				t.Fatal(err)
			}
			if !fixture.container {
				undone, err = removeEmptyPackApplyMCPContainer(undone, entry)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(undone, before) {
				t.Errorf("after undo = %q, want %q", undone, before)
			}
		})
	}
}

func TestPackApplyNativeJSON_RefusesAmbiguousDocument(t *testing.T) {
	entry := packApplyMCP{path: ".mcp.json", container: "mcpServers", name: "docs",
		value: json.RawMessage(`{"command":"fixture-program"}`)}
	for _, data := range []string{
		`{"mcpServers":{},"mcpServers":{}}`,
		`{"mcpServers":{"docs":{},"docs":{}}}`,
		`{"mcpServers":{"docs":{"command":"first","command":"second"}}}`,
		`{"mcpServers":[]}`,
		`{"mcpServers":{"docs":null}}`,
		`{"mcpServers":{}} {}`,
		``,
	} {
		_, err := editPackApplyMCP([]byte(data), entry, false)
		if err == nil || !strings.Contains(err.Error(), entry.path) {
			t.Errorf("editing %q: want refusal naming %s, got %v", data, entry.path, err)
		}
	}
}

func TestPackApplyNativeJSON_PreservesAnEditedCreatedContainer(t *testing.T) {
	entry := packApplyMCP{path: ".cursor/mcp.json", container: "mcpServers", name: "docs"}
	for _, input := range []string{
		`{"mcpServers":{"other":{"command":"fixture-other"}}}`,
		`{"mcpServers":{/* keep this user note */}}`,
	} {
		out, err := removeEmptyPackApplyMCPContainer([]byte(input), entry)
		if err != nil || string(out) != input {
			t.Errorf("created container cleanup = %q, %v, want %q", out, err, input)
		}
	}
}

func TestPackApplyNativeTOML_AddAndRemovePreserveOriginalBytes(t *testing.T) {
	entry := packApplyMCP{path: ".codex/config.toml", container: "mcp_servers", name: "docs.preview",
		value: json.RawMessage(`{"command":"fixture-program","env":{"FIXTURE":"sample"}}`),
		table: []byte("[mcp_servers.\"docs.preview\"]\ncommand = \"fixture-program\"\n\n[mcp_servers.\"docs.preview\".env]\nFIXTURE = \"sample\"\n")}
	for _, before := range []string{
		"# project defaults\n[features]\nmode = 'safe'   # keep text\n\n[mcp_servers.other]\ncommand = 'fixture-other'\n",
		"\xef\xbb\xbf# project defaults\r\n[features]\r\nmode = 'safe'   # keep text",
		"\xef\xbb\xbf# project defaults\r\n[features]\r\nmode = 'safe'   # keep text\r\n",
		"",
	} {
		after, err := editPackApplyMCP([]byte(before), entry, false)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(after, []byte(before)) {
			t.Errorf("existing bytes changed: %q, before %q", after, before)
		}
		if got, present, err := readPackApplyMCP(after, entry); err != nil || !present || !bytes.Equal(got, entry.value) {
			t.Errorf("native TOML value = %s, %v, %v", got, present, err)
		}
		undone, err := editPackApplyMCP(after, entry, true)
		if err != nil || string(undone) != before {
			t.Errorf("after undo = %q, %v, want %q", undone, err, before)
		}
	}
}

func TestPackApplyNativeTOML_ReplacesOnlyTheNamedTable(t *testing.T) {
	entry := packApplyMCP{path: ".codex/config.toml", container: "mcp_servers", name: "docs",
		value: json.RawMessage(`{"command":"fixture-new"}`), table: []byte("[mcp_servers.docs]\ncommand = 'fixture-new'\n")}
	const before = "# heading\n[mcp_servers.docs]\ncommand = 'fixture-old'\n\n# other table\n[features]\nmode = 'safe'\n\n[mcp_servers.docs.env]\nSAMPLE = 'old'\n"
	const want = "# heading\n[mcp_servers.docs]\ncommand = 'fixture-new'\n\n# other table\n[features]\nmode = 'safe'\n\n"
	got, err := editPackApplyMCP([]byte(before), entry, false)
	if err != nil || string(got) != want {
		t.Errorf("replacement = %q, %v, want %q", got, err, want)
	}
}

func TestPackApplyNativeTOML_RefusesUnboundedEdits(t *testing.T) {
	entry := packApplyMCP{path: ".codex/config.toml", container: "mcp_servers", name: "docs",
		value: json.RawMessage(`{"command":"fixture-program"}`), table: []byte("[mcp_servers.docs]\ncommand = 'fixture-program'\n")}
	for _, before := range []string{
		"mcp_servers.docs = { command = 'fixture-program' }\n",
		"mcp_servers.docs.command = 'fixture-other'\n[mcp_servers.docs.env]\nSAMPLE = 'old'\n",
		"[mcp_servers.docs]\ncommand = 'fixture-one'\n[mcp_servers.docs]\ncommand = 'fixture-two'\n",
	} {
		if _, err := editPackApplyMCP([]byte(before), entry, true); err == nil || !strings.Contains(err.Error(), entry.path) {
			t.Errorf("editing %q: want refusal naming %s, got %v", before, entry.path, err)
		}
	}
	entry.table = append(entry.table, []byte("[features]\nmode = 'safe'\n")...)
	if _, err := editPackApplyMCP(nil, entry, false); err == nil {
		t.Error("accepted a rendered fragment with an unrelated table")
	}
}
