package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/lsp"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestLSPLinter_ReportsConfigParseFailure(t *testing.T) {
	dir := newProject(t)
	path := filepath.Join(dir, config.ConfigFileName)
	writeFile(t, path, "version: 1\ntargets: [claude]\n: : :\n")
	diagnostics, err := lspLinter(dir)
	if err == nil {
		t.Fatal("loading failure must return an error")
	}
	requireLSPLoadDiagnostic(t, diagnostics, path, "AAI-004", 2)
}

func TestLSPLinter_ReportsSpecParseFailure(t *testing.T) {
	dir := newProject(t)
	path := filepath.Join(dir, ".agnostic-ai", "rules", "broken.md")
	writeFile(t, path, "---\nname: broken\n: : :\n---\nBody\n")
	diagnostics, err := lspLinter(dir)
	if err == nil {
		t.Fatal("loading failure must return an error")
	}
	requireLSPLoadDiagnostic(t, diagnostics, path, "AAI-001", 1)
}

func TestLSPLinter_ReportsLocalConfigParseFailure(t *testing.T) {
	dir := newProject(t)
	path := filepath.Join(dir, config.LocalOverrideFileName)
	writeFile(t, path, "targets: [claude]\n# local settings\n: : :\n")
	diagnostics, err := lspLinter(dir)
	if err == nil {
		t.Fatal("loading failure must return an error")
	}
	requireLSPLoadDiagnostic(t, diagnostics, path, "AAI-004", 2)
}

func TestLSPLinter_ReportsYAMLSpecParseFailure(t *testing.T) {
	dir := newProject(t)
	path := filepath.Join(dir, ".agnostic-ai", "hooks", "broken.yaml")
	writeFile(t, path, "name: broken\nevent: PreToolUse\n: : :\n")
	diagnostics, err := lspLinter(dir)
	if err == nil {
		t.Fatal("loading failure must return an error")
	}
	requireLSPLoadDiagnostic(t, diagnostics, path, "AAI-001", 2)
}

func requireLSPLoadDiagnostic(t *testing.T, diagnostics map[string][]lsp.Diagnostic, path, code string, line int) {
	t.Helper()
	got := diagnostics[path]
	if len(got) != 1 {
		t.Fatalf("%s diagnostics = %+v, want one load error", path, got)
	}
	if got[0].Code != code || got[0].Severity != lsp.SeverityError || got[0].Range.Start.Line != line {
		t.Errorf("diagnostic = %+v, want code %s, error severity and line %d", got[0], code, line)
	}
}

func TestLSPLinter_ReportsLayerResolutionFailureAsWorkspaceError(t *testing.T) {
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.ConfigFileName), "version: 1\nbuiltins: [unknown-layer]\n")
	diagnostics, err := lspLinter(dir)
	if err == nil || !strings.Contains(err.Error(), "unknown-layer") {
		t.Fatalf("layer failure = %v", err)
	}
	if len(diagnostics) != 0 {
		t.Errorf("failure without source must not invent a document: %+v", diagnostics)
	}
}

func TestLSPLinter_LocalConfigShapeFailureNamesTheLocalFile(t *testing.T) {
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.LocalOverrideFileName), "targets: {wrong: shape}\n")
	diagnostics, err := lspLinter(dir)
	if err == nil || !strings.Contains(err.Error(), config.LocalOverrideFileName+":1: targets: expected a list, got a map") {
		t.Fatalf("local config failure = %v", err)
	}
	local := diagnostics[filepath.Join(dir, config.LocalOverrideFileName)]
	if len(diagnostics) != 1 || len(local) != 1 || local[0].Range.Start.Line != 0 {
		t.Errorf("want one diagnostic on line 1 of the local file: %+v", diagnostics)
	}
}

func TestLSPLinter_CleanProjectReturnsSuccessfulEmptyResult(t *testing.T) {
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
	diagnostics, err := lspLinter(dir)
	if err != nil || len(diagnostics) != 0 {
		t.Errorf("clean project = %+v, %v", diagnostics, err)
	}
}

func TestLSPLoadFailure_UsesSourceWithoutParserPosition(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.md")
	diagnostics, err := lspLoadFailure(dir, errs.Coded(errs.CodeSpecParse, "%s: cannot parse document", path))
	if err == nil {
		t.Fatal("failure must not become successful lint")
	}
	requireLSPLoadDiagnostic(t, diagnostics, path, "AAI-001", 0)
}

func TestLSPErrorLocation_ParsesWindowsPathAndColumn(t *testing.T) {
	path, position := lspErrorLocation(errs.Coded(errs.CodeSpecParse, `C:\project with spaces\rules\broken.md:4:7: bad YAML`))
	if path != `C:\project with spaces\rules\broken.md` || position != (lsp.Position{Line: 3, Character: 6}) {
		t.Errorf("location = %q, %+v", path, position)
	}
}

func TestLSPLinter_ProtocolClearsCorrectedAndDeletedSources(t *testing.T) {
	dir := newProject(t)
	configPath := filepath.Join(dir, config.ConfigFileName)
	specPath := filepath.Join(dir, ".agnostic-ai", "rules", "broken.md")
	triggerPath := filepath.Join(dir, ".agnostic-ai", "rules", "trigger.md")
	goodConfig := "version: 1\ntargets: [claude]\n"
	writeFile(t, configPath, goodConfig)
	writeFile(t, triggerPath, "---\nname: trigger\n---\nBe brief.\n")
	call := 0
	linter := func(root string) (map[string][]lsp.Diagnostic, error) {
		call++
		switch call {
		case 2:
			writeFile(t, configPath, goodConfig+": : :\n")
		case 3:
			writeFile(t, configPath, goodConfig)
		case 4:
			writeFile(t, specPath, "---\nname: broken\n: : :\n---\nBody.\n")
		case 5:
			if err := os.Remove(specPath); err != nil {
				t.Fatal(err)
			}
		}
		return lspLinter(root)
	}
	var in, out bytes.Buffer
	writer := lsp.NewWriter(&in)
	send := func(message map[string]any) {
		t.Helper()
		if err := writer.Send(message); err != nil {
			t.Fatal(err)
		}
	}
	uri := func(path string) string {
		path = filepath.ToSlash(path)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return (&url.URL{Scheme: "file", Path: path}).String()
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"rootUri": uri(dir)}})
	send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": uri(triggerPath)}}})
	for _, path := range []string{configPath, triggerPath, specPath, triggerPath} {
		send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didSave", "params": map[string]any{"textDocument": map[string]any{"uri": uri(path)}}})
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "exit"})
	if err := lsp.New(&in, &out, linter).Run(); err != nil {
		t.Fatal(err)
	}
	reader := lsp.NewReader(&out)
	found, cleared := map[string]bool{}, map[string]bool{}
	for {
		message, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if message.Method != "textDocument/publishDiagnostics" {
			continue
		}
		var params struct {
			URI         string           `json:"uri"`
			Diagnostics []lsp.Diagnostic `json:"diagnostics"`
		}
		if err := json.Unmarshal(message.Params, &params); err != nil {
			t.Fatal(err)
		}
		if len(params.Diagnostics) > 0 {
			found[params.URI] = true
		} else if found[params.URI] {
			cleared[params.URI] = true
		}
	}
	for _, path := range []string{configPath, specPath} {
		if !found[uri(path)] || !cleared[uri(path)] {
			t.Errorf("%s must publish error then clear: found=%v, cleared=%v", path, found[uri(path)], cleared[uri(path)])
		}
	}
}

func TestLSPLinter_ReportsUnknownConfigKeyPosition(t *testing.T) {
	dir := newProject(t)
	path := filepath.Join(dir, config.ConfigFileName)
	writeFile(t, path, "version: 1\ntargets: [claude]\nunknown-setting: true\n")
	diagnostics, err := lspLinter(dir)
	if err == nil {
		t.Fatal("unknown setting must fail loading")
	}
	requireLSPLoadDiagnostic(t, diagnostics, path, "AAI-004", 2)
}

func TestLSPLinter_ReportsTargetRefusal(t *testing.T) {
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.ConfigFileName), "version: 1\ntargets: [claude, codebuddy]\n")
	agent := filepath.Join(dir, ".agnostic-ai", "agents", "reviewer2.md")
	writeFile(t, agent, "---\nname: reviewer2\ndescription: Reviews code.\n---\n\nReview the diff.\n")
	diagnostics, err := lspLinter(dir)
	if err != nil {
		t.Fatal(err)
	}
	for path, list := range diagnostics {
		for _, d := range list {
			if d.Code == "LINT053" {
				if resolved, _ := filepath.EvalSymlinks(path); resolved != mustEvalSymlinks(t, agent) {
					t.Errorf("LINT053 on %s, want %s", path, agent)
				}
				return
			}
		}
	}
	t.Errorf("editor must show LINT053 as lint does: %+v", diagnostics)
}

func TestLSPLinter_DefersClaudeEnvRefusalWhenCommitScopeNeedsARender(t *testing.T) {
	dir := newProject(t)
	path := filepath.Join(dir, config.ConfigFileName)
	local := filepath.Join(dir, ".agnostic-ai", "local", "settings", "build.yaml")
	writeFile(t, local, "x-claude:\n  env: local-value\n")
	const cfg = "version: 1\ntargets: [claude]\n"
	for _, scope := range []struct {
		name, commit string
		want         bool
	}{
		{name: "local", want: true},
		{name: "direct", commit: "claude:settings"},
		{name: "indirect", commit: "claude:hooks"},
	} {
		t.Run(scope.name, func(t *testing.T) {
			configText := cfg
			if scope.commit != "" {
				configText += "gitignore:\n  enabled: true\n  commit: [" + scope.commit + "]\n"
			}
			writeFile(t, path, configText)
			diagnostics, err := lspLinter(dir)
			if err != nil {
				t.Fatal(err)
			}
			reported := false
			for _, list := range diagnostics {
				for _, d := range list {
					if d.Code == "LINT053" && strings.Contains(d.Message, "x-claude.env must be a mapping") {
						reported = true
					}
				}
			}
			if reported != scope.want {
				t.Errorf("Claude env refusal reported = %t, want %t; diagnostics: %+v", reported, scope.want, diagnostics)
			}
		})
	}
}

func mustEvalSymlinks(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestLSPLinter_HookWithoutCommandPointsAtTheMisspelledKey(t *testing.T) {
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
	hook := filepath.Join(dir, ".agnostic-ai", "hooks", "bad.yaml")
	writeFile(t, hook, "event: PreToolUse\nrun: echo hi\n")
	diagnostics, err := lspLinter(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range diagnostics {
		for _, d := range list {
			if d.Code != "LINT052" {
				continue
			}
			want := lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 2}}
			if d.Range != want {
				t.Errorf("LINT052 range = %+v, want the `run:` line %+v", d.Range, want)
			}
			return
		}
	}
	t.Fatalf("no LINT052 diagnostic: %+v", diagnostics)
}

func TestLintFindingToDiagnostic_WithoutLineCoversTheFirstLine(t *testing.T) {
	d := lintFindingToDiagnostic(lintFinding{Code: "LINT001", Severity: lintWarn, Path: "a.md", Message: "empty"})
	want := lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 1}}
	if d.Range != want {
		t.Errorf("range = %+v, want the whole first line %+v", d.Range, want)
	}
}

func TestTopLevelKeyLine(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, content, key string
		want               int
	}{
		{"hook.yaml", "event: PreToolUse\nrun: echo hi\n", "run", 2},
		{"quoted.yaml", "event: Stop\n\"run\" : echo hi\n", "run", 2},
		{"nested.yaml", "event: Stop\nhooks:\n  run: echo hi\n", "run", 0},
		{"prefix.yaml", "runner: x\nrun: echo hi\n", "run", 2},
		{"crlf.yaml", "event: Stop\r\nrun: echo hi\r\n", "run", 2},
		{"rule.md", "---\nname: a\nglobs: x\n---\nglobs: body text\n", "globs", 3},
		{"body.md", "---\nname: a\n---\nglobs: body text\n", "globs", 0},
		{"plain.md", "globs: body text\n", "globs", 0},
	}
	for _, tc := range cases {
		path := filepath.Join(dir, tc.name)
		writeFile(t, path, tc.content)
		if got := topLevelKeyLine(path, tc.key); got != tc.want {
			t.Errorf("%s: line of %q = %d, want %d", tc.name, tc.key, got, tc.want)
		}
	}
	if got := topLevelKeyLine(filepath.Join(dir, "missing.yaml"), "run"); got != 0 {
		t.Errorf("missing file = %d, want 0", got)
	}
}

// runLSPCommand runs the lsp command on an empty input stream, so the
// server stops at once when the arguments let it start.
func runLSPCommand(t *testing.T, args ...string) error {
	t.Helper()
	newProject(t)
	root := NewRootCmd("test")
	root.SetIn(strings.NewReader(""))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs(append([]string{"lsp"}, args...))
	return root.Execute()
}

func TestLSP_StartsWithStrayArguments(t *testing.T) {
	if err := runLSPCommand(t, "extra"); err != nil {
		t.Errorf("lsp extra on an empty stream = %v, want nil", err)
	}
}

func TestLSP_StartsWithoutArguments(t *testing.T) {
	if err := runLSPCommand(t); err != nil {
		t.Errorf("lsp on an empty stream = %v, want nil", err)
	}
}

func TestLSP_AcceptsStdioFlag(t *testing.T) {
	if err := runLSPCommand(t, "--stdio"); err != nil {
		t.Errorf("lsp --stdio on an empty stream = %v, want nil", err)
	}
}

func TestLSP_ReportsTheCLIVersion(t *testing.T) {
	newProject(t)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = read.Close() }()
	var in bytes.Buffer
	if err := lsp.NewWriter(&in).Send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	// The server writes the protocol to the process stdout.
	stdout := os.Stdout
	os.Stdout = write
	root := NewRootCmd("1.2.3")
	root.SetIn(&in)
	root.SetArgs([]string{"lsp"})
	err = root.Execute()
	os.Stdout = stdout
	_ = write.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"serverInfo":{"name":"agnostic-ai","version":"1.2.3"}`) {
		t.Errorf("initialize response = %s, want the CLI version", out)
	}
}

// lspSubfolderSession starts the command's server in the `.agnostic-ai`
// folder of a project whose hook has a lint finding, sends initialize
// with params and opens openURI ("" for the hook file). It reports
// whether the hook finding was published and the workspace errors shown.
func lspSubfolderSession(t *testing.T, params func(dir string) map[string]any, openURI string) (published bool, errorsShown []string) {
	t.Helper()
	return lspSessionBelowProject(t, func(dir string) string { return filepath.Join(dir, ".agnostic-ai") }, params, openURI)
}

// lspSessionBelowProject is lspSubfolderSession with the folder to start
// in chosen by start, which gets the project folder.
func lspSessionBelowProject(t *testing.T, start func(dir string) string, params func(dir string) map[string]any, openURI string) (published bool, errorsShown []string) {
	t.Helper()
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
	hook := filepath.Join(dir, ".agnostic-ai", "hooks", "bad.yaml")
	writeFile(t, hook, "event: PreToolUse\nrun: echo hi\n")
	testutil.Chdir(t, start(dir))
	if openURI == "" {
		openURI = (&url.URL{Scheme: "file", Path: filepath.ToSlash(hook)}).String()
	}

	var in, out bytes.Buffer
	writer := lsp.NewWriter(&in)
	for _, message := range []map[string]any{
		{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": params(dir)},
		{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{"textDocument": map[string]any{"uri": openURI}}},
	} {
		if err := writer.Send(message); err != nil {
			t.Fatal(err)
		}
	}
	if err := newLSPServer(&in, &out, "test").Run(); err != nil {
		t.Fatal(err)
	}
	reader := lsp.NewReader(&out)
	for {
		message, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if message.Method == "window/showMessage" {
			errorsShown = append(errorsShown, string(message.Params))
		}
		if message.Method == "textDocument/publishDiagnostics" && strings.Contains(string(message.Params), "LINT052") {
			published = true
		}
	}
	return published, errorsShown
}

func TestLSP_WithoutRootURIFindsTheProjectAboveTheWorkingDirectory(t *testing.T) {
	published, errorsShown := lspSubfolderSession(t, func(string) map[string]any { return map[string]any{"rootUri": nil} }, "")
	if len(errorsShown) != 0 {
		t.Errorf("unexpected workspace errors: %v", errorsShown)
	}
	if !published {
		t.Error("the hook finding must be published from a subfolder of the project")
	}
}

func TestLSP_WithoutRootURIStopsAtANestedGitRepository(t *testing.T) {
	isolateGit(t)
	published, errorsShown := lspSessionBelowProject(t, func(dir string) string {
		nested := filepath.Join(dir, "vendor", "nested")
		gitInit(t, nested)
		return nested
	}, func(string) map[string]any { return map[string]any{"rootUri": nil} }, "")
	if published {
		t.Error("a nested repository with no config must not publish the findings of the project around it")
	}
	if len(errorsShown) != 1 || !strings.Contains(errorsShown[0], "AAI-003") || !strings.Contains(errorsShown[0], "nested. Fix") {
		t.Errorf("workspace errors = %v, want the missing config in the nested repository", errorsShown)
	}
}

func TestLSP_RootURIWithoutConfigBelowAProjectReportsTheMissingConfig(t *testing.T) {
	published, errorsShown := lspSubfolderSession(t, func(dir string) map[string]any {
		return map[string]any{"rootUri": (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(dir, ".agnostic-ai"))}).String()}
	}, "")
	if published {
		t.Error("a root the client names must not be replaced by the project above it")
	}
	if len(errorsShown) != 1 || !strings.Contains(errorsShown[0], "AAI-003") || !strings.Contains(errorsShown[0], ".agnostic-ai. Fix") {
		t.Errorf("workspace errors = %v, want the missing config in the named root", errorsShown)
	}
}

func TestLSP_NonFileRootURINeverLintsTheWorkingDirectoryProject(t *testing.T) {
	const remote = "vscode-remote://ssh-remote+host/work"
	for _, params := range []map[string]any{
		{"rootUri": remote},
		{"rootUri": nil, "workspaceFolders": []any{map[string]any{"uri": remote}}},
	} {
		published, errorsShown := lspSubfolderSession(t, func(string) map[string]any { return params }, remote+"/.agnostic-ai/hooks/bad.yaml")
		if published {
			t.Errorf("%v: a remote workspace must not publish the local checkout's findings", params)
		}
		if len(errorsShown) != 1 || !strings.Contains(errorsShown[0], "AAI-003") {
			t.Errorf("%v: workspace errors = %v, want the missing config", params, errorsShown)
		}
	}
}

func TestLSPProjectRoot(t *testing.T) {
	dir := newProject(t)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	nested := filepath.Join(dir, "a", "b")
	inner := filepath.Join(dir, "inner")
	bare := t.TempDir()
	for _, folder := range []string{nested, inner} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(inner, config.LegacyConfigFileName), "version: 1\n")
	user := t.TempDir()
	belowUser := filepath.Join(user, "notes")
	if err := os.MkdirAll(belowUser, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(user, config.ConfigFileName), "version: 1\n")
	t.Setenv(envUserRoot, user)
	for _, tc := range []struct{ name, root, want string }{
		{"the root itself", dir, dir},
		{"a folder below the project", nested, mustEvalSymlinks(t, dir)},
		{"the nearest config wins", inner, inner},
		{"no project above", bare, bare},
		{"the user source root itself", user, user},
		{"a folder below the user source root", belowUser, belowUser},
	} {
		if got := lspProjectRoot(tc.root); got != tc.want {
			t.Errorf("%s: project root of %s = %s, want %s", tc.name, tc.root, got, tc.want)
		}
	}
}

func TestLSPLinter_ClaudeBodySyntaxPointsAtTheLineItsMessageNames(t *testing.T) {
	dir := newProject(t)
	writeFile(t, filepath.Join(dir, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	skill := filepath.Join(dir, ".agnostic-ai", "skills", "pr", "SKILL.md")
	writeFile(t, skill, "---\nname: pr\ndescription: Summarize the branch.\n---\n\nSummarize the branch.\n\nReview $ARGUMENTS first.\n")
	diagnostics, err := lspLinter(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range diagnostics {
		for _, d := range list {
			if d.Code != "LINT019" {
				continue
			}
			// `$ARGUMENTS` is on line 8 of the file, index 7.
			want := lsp.Range{Start: lsp.Position{Line: 7}, End: lsp.Position{Line: 8}}
			if d.Range != want || !strings.Contains(d.Message, "line 8:") {
				t.Errorf("LINT019 = %+v, want range %+v and a message naming line 8", d, want)
			}
			return
		}
	}
	t.Fatalf("no LINT019 diagnostic: %+v", diagnostics)
}
