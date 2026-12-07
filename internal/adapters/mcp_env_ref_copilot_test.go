package adapters

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/copilot"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func copilotRefMCPs() []spec.Entry {
	return []spec.Entry{
		{Kind: spec.KindMCP, Name: "gh", Meta: map[string]any{
			"command": "gh-mcp",
			"args":    []any{"--token", "${GH_TOKEN}"},
			"env":     map[string]any{"GITHUB_TOKEN": "${GITHUB_TOKEN}", "DEBUG": "1"},
		}},
		{Kind: spec.KindMCP, Name: "api", Meta: map[string]any{
			"type":    "http",
			"url":     "https://api.example.com/mcp",
			"headers": map[string]any{"Authorization": "Bearer ${API_KEY}"},
		}},
		{Kind: spec.KindMCP, Name: "dflt", Meta: map[string]any{
			"command": "d-mcp",
			"env":     map[string]any{"MODE": "${MODE:-dev}", "TOKEN": "${TOKEN}"},
		}},
	}
}

func emitCopilotFiles(t *testing.T, root bool) (map[string]string, string) {
	t.Helper()
	return emitCopilotMCPs(t, root, copilotRefMCPs())
}

func emitCopilotMCPs(t *testing.T, root bool, mcps []spec.Entry) (map[string]string, string) {
	t.Helper()
	testutil.TempCwd(t)
	var notes bytes.Buffer
	old := emit.Warner()
	emit.SetWarner(&notes)
	ResetCoverageNotes()
	t.Cleanup(func() { emit.SetWarner(old); ResetCoverageNotes() })
	a, err := Resolve("copilot")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Targets: []string{"copilot"}}
	if root {
		cfg.Outputs = map[string]config.Output{"copilot": {RootMCPFile: ".mcp.json"}}
	}
	sess := NewSession()
	sess.StartCapture()
	if err := EmitWithProvenance(sess, a, spec.NewBundle(mcps), cfg, false); err != nil {
		sess.StopCapture()
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range sess.StopCapture() {
		files[f.Path] = f.Content
	}
	FlushCoverageNotes()
	return files, notes.String()
}

func TestMCPEnvRefs_CopilotWritesEachFileItsOwnForm(t *testing.T) {
	files, notes := emitCopilotFiles(t, false)
	cli, editor := files[".github/mcp.json"], files[".vscode/mcp.json"]
	for _, want := range []string{`"GITHUB_TOKEN": "${GITHUB_TOKEN}"`, `"Authorization": "Bearer ${API_KEY}"`, `"${GH_TOKEN}"`, `"MODE": "${MODE:-dev}"`, `"DEBUG": "1"`} {
		if !strings.Contains(cli, want) {
			t.Errorf(".github/mcp.json missing %s in:\n%s", want, cli)
		}
	}
	for _, want := range []string{`"GITHUB_TOKEN": "${env:GITHUB_TOKEN}"`, `"Authorization": "Bearer ${env:API_KEY}"`, `"${env:GH_TOKEN}"`, `"TOKEN": "${env:TOKEN}"`, `"DEBUG": "1"`} {
		if !strings.Contains(editor, want) {
			t.Errorf(".vscode/mcp.json missing %s in:\n%s", want, editor)
		}
	}
	if strings.Contains(editor, "${GITHUB_TOKEN}") || strings.Contains(editor, "${API_KEY}") {
		t.Errorf(".vscode/mcp.json holds the CLI form:\n%s", editor)
	}
	if strings.Contains(cli, "${env:") {
		t.Errorf(".github/mcp.json holds the editor form:\n%s", cli)
	}
	if strings.Contains(editor, "MODE") {
		t.Errorf(".vscode/mcp.json documents no default value, so MODE must be left out:\n%s", editor)
	}
	if !strings.Contains(notes, "MODE") || strings.Contains(notes, "no environment reference form") {
		t.Errorf("want a note for the default in the editor file only:\n%s", notes)
	}
}

func TestMCPEnvRefs_CopilotRootFileUsesTheCLIForm(t *testing.T) {
	files, _ := emitCopilotFiles(t, true)
	root := files[".mcp.json"]
	if !strings.Contains(root, `"GITHUB_TOKEN": "${GITHUB_TOKEN}"`) || strings.Contains(root, "${env:") {
		t.Errorf(".mcp.json:\n%s", root)
	}
}

func TestMCPURLArgsRefs_CopilotKeepsArgsAndDropsURL(t *testing.T) {
	kept, notes := rewriteURLArgs(t, "copilot", urlArgsRefMCPs())
	if _, ok := kept["api"]; ok {
		t.Errorf("url reference must leave the server out: %v", kept["api"])
	}
	if _, ok := kept["gh"]; !ok {
		t.Errorf("args reference keeps the server")
	}
	if !strings.Contains(notes, "server api reads ${API_HOST} in `url`") || strings.Contains(notes, "in `args`") {
		t.Errorf("notes:\n%s", notes)
	}
}

func copilotEscapeMCPs() []spec.Entry {
	return []spec.Entry{
		{Kind: spec.KindMCP, Name: "lit", Meta: map[string]any{
			"command": "lit-mcp",
			"args":    []any{"--name", "$${ARG_NAME}"},
			"env":     map[string]any{"ROOT": "$${workspaceFolder}", "LIT": "$${ENV_NAME}"},
		}},
		{Kind: spec.KindMCP, Name: "web", Meta: map[string]any{
			"type":    "http",
			"url":     "https://api.example.com/mcp",
			"headers": map[string]any{"X-Lit": "$${HEADER_NAME}"},
		}},
	}
}

func TestMCPEnvRefs_CopilotEscapeIsALiteralInEveryFile(t *testing.T) {
	files, _ := emitCopilotMCPs(t, true, copilotEscapeMCPs())
	for _, path := range []string{".github/mcp.json", ".mcp.json", ".vscode/mcp.json"} {
		got := files[path]
		for _, want := range []string{`"ROOT": "${workspaceFolder}"`, `"LIT": "${ENV_NAME}"`, `"X-Lit": "${HEADER_NAME}"`, `"${ARG_NAME}"`} {
			if !strings.Contains(got, want) {
				t.Errorf("%s missing %s in:\n%s", path, want, got)
			}
		}
		if strings.Contains(got, "${env:") || strings.Contains(got, "$$") {
			t.Errorf("%s turned an escape into a reference or kept it:\n%s", path, got)
		}
	}
}

func TestMCPEnvRefs_CopilotUserFileKeepsTheCLIForm(t *testing.T) {
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)
	servers, ok := UserMCPServers("copilot", append(copilotRefMCPs(), copilotEscapeMCPs()...))
	if !ok {
		t.Fatal("copilot has a user MCP renderer")
	}
	got := mustJSON(t, servers)
	for _, want := range []string{`"GITHUB_TOKEN":"${GITHUB_TOKEN}"`, `"Authorization":"Bearer ${API_KEY}"`, `"${GH_TOKEN}"`, `"MODE":"${MODE:-dev}"`, `"ROOT":"${workspaceFolder}"`, `"LIT":"${ENV_NAME}"`, `"X-Lit":"${HEADER_NAME}"`, `"${ARG_NAME}"`} {
		if !strings.Contains(got, want) {
			t.Errorf("user file missing %s in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "${env:") || strings.Contains(got, "$$") {
		t.Errorf("user file:\n%s", got)
	}
}

func TestMCPEnvRefs_CopilotEditorFileRoundTrips(t *testing.T) {
	server := map[string]any{
		"command": "rt-mcp",
		"args":    []any{"${ARG_LIT}", "${env:ARG_REF}"},
		"env":     map[string]any{"LIT": "${ENV_LIT}", "REF": "${env:ENV_REF}"},
	}
	copilot.ReadVSCodeMCPEnvRefs(server)
	files, _ := emitCopilotMCPs(t, false, []spec.Entry{{Kind: spec.KindMCP, Name: "rt", Meta: server}})
	editor := files[".vscode/mcp.json"]
	for _, want := range []string{`"LIT": "${ENV_LIT}"`, `"REF": "${env:ENV_REF}"`, `"${ARG_LIT}"`, `"${env:ARG_REF}"`} {
		if !strings.Contains(editor, want) {
			t.Errorf(".vscode/mcp.json missing %s in:\n%s", want, editor)
		}
	}
}

func TestMCPEnvRefs_CopilotDefaultNoteNamesTheEditorFile(t *testing.T) {
	_, notes := emitCopilotFiles(t, false)
	if !strings.Contains(notes, ".vscode/mcp.json") {
		t.Errorf("want the default note to name .vscode/mcp.json:\n%s", notes)
	}
}

func TestMCPURLArgsRefs_CopilotEditorOnlyDropNamesTheFile(t *testing.T) {
	files, notes := emitCopilotMCPs(t, false, []spec.Entry{{Kind: spec.KindMCP, Name: "port", Meta: map[string]any{
		"command": "p-mcp",
		"args":    []any{"${PORT:-80}"},
	}}})
	if cli := files[".github/mcp.json"]; !strings.Contains(cli, `"${PORT:-80}"`) {
		t.Errorf(".github/mcp.json lost the server:\n%s", cli)
	}
	if editor := files[".vscode/mcp.json"]; strings.Contains(editor, "p-mcp") {
		t.Errorf(".vscode/mcp.json kept a default it cannot read:\n%s", editor)
	}
	if !strings.Contains(notes, "leaves the server out of .vscode/mcp.json") {
		t.Errorf("want the note to name .vscode/mcp.json:\n%s", notes)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
