package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Sync references in `url` and `args`, then import the native file
// back: the specs must say the same references and keep the literals,
// and a second sync must write the same bytes.
func TestImportAmp_KeepsRemoteTransportAndOAuthOnSync(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [amp]\n")
	path := filepath.Join(dir, ".amp", "settings.json")
	writeFile(t, path, `{"amp.mcpServers":{"remote":{"url":"https://audit.invalid/mcp","transport":"sse","oauth":{"clientId":"audit-client","authUrl":"https://audit.invalid/authorize","tokenUrl":"https://audit.invalid/token","scopes":["audit.read"]}}}}`)
	execCLI(t, "import", "amp")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	execCLI(t, "sync", "-t", "amp")
	got := readFile(t, path)
	for _, want := range []string{`"transport": "sse"`, `"clientId": "audit-client"`, `"authUrl": "https://audit.invalid/authorize"`, `"tokenUrl": "https://audit.invalid/token"`, `"audit.read"`} {
		if !strings.Contains(got, want) {
			t.Errorf("Amp settings missing %s: %s", want, got)
		}
	}
	execCLI(t, "sync", "--check")
	execCLI(t, "lint")
}

func TestImportMCP_URLArgsRefsRoundTrip(t *testing.T) {
	for target, tc := range map[string]struct{ native, url, arg string }{
		"copilot":  {".vscode/mcp.json", `"https://${env:API_HOST}/mcp"`, `"${env:GH_TOKEN}"`},
		"claude":   {".mcp.json", `"https://${API_HOST}/mcp"`, `"${GH_TOKEN}"`},
		"windsurf": {".devin/mcp_config.json", `"https://${env:API_HOST}/mcp"`, `"${env:GH_TOKEN}"`},
		"opencode": {"opencode.json", `"https://{env:API_HOST}/mcp"`, `"{env:GH_TOKEN}"`},
		"continue": {".continue/mcpServers/gh.yaml", "", "${{ secrets.GH_TOKEN }}"},
	} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			captureLog(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
			gh := "name: gh\ncommand: gh-mcp\nargs:\n  - --token\n  - ${GH_TOKEN}\n  - --root\n  - ${workspaceFolder}\n  - pa55$word\n"
			api := "name: api\ntype: sse\nurl: https://${API_HOST}/mcp\n"
			plain := "name: plain\ntype: sse\nurl: https://mcp.example.com/mcp?$filter=x\n"
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"), gh)
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "api.yaml"), api)
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "plain.yaml"), plain)

			execCLI(t, "sync", "-t", target)
			files := snapshotEmitted(t, dir)
			native := files[tc.native]
			if target == "copilot" {
				cli := files[".github/mcp.json"]
				if strings.Contains(cli, `"api"`) || !strings.Contains(cli, `"plain"`) {
					t.Errorf("Copilot CLI must omit only the server with an unsupported URL reference:\n%s", cli)
				}
			}
			for _, want := range []string{tc.url, tc.arg, "${workspaceFolder}", "pa55$word"} {
				if !strings.Contains(native, want) {
					t.Fatalf("%s lacks %s:\n%s", tc.native, want, native)
				}
			}
			if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
				t.Fatal(err)
			}
			execCLI(t, "import", target)

			for file, wants := range map[string][]string{
				"gh.yaml":    {"- ${GH_TOKEN}", "- ${workspaceFolder}", "- pa55$word"},
				"api.yaml":   {"url: https://${API_HOST}/mcp"},
				"plain.yaml": {"url: https://mcp.example.com/mcp?$filter=x"},
			} {
				got := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", file))
				for _, want := range wants {
					if !strings.Contains(got, want) {
						t.Errorf("%s lacks %q:\n%s", file, want, got)
					}
				}
			}
			execCLI(t, "sync", "-t", target)
			if second := snapshotEmitted(t, dir)[tc.native]; second != native {
				t.Errorf("%s changed after import:\n%s\nwant:\n%s", tc.native, second, native)
			}
			execCLI(t, "sync", "--check", "-t", target)
		})
	}
}

func TestImportMCP_URLShellQuotedCredentialLeavesServerOut(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	log := captureLog(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{
  "single": {"command": "sh", "args": ["-c", "exec npx mcp-remote https://x.example/mcp?'token=T0KEN'"]},
  "double": {"command": "sh", "args": ["-c", "exec npx mcp-remote https://x.example/mcp?\"token=T0KEN\""]},
  "split":  {"command": "sh", "args": ["-c", "exec npx mcp-remote https://x.example/mcp'?token'='T0KEN'"]},
  "escaped": {"command": "sh", "args": ["-c", "exec npx mcp-remote https://x.example/mcp?tok\\en=T0KEN"]},
  "plain":  {"command": "sh", "args": ["-c", "exec npx mcp-remote 'https://x.example/mcp?page=2'"]}}}`)
	execCLI(t, "import", "claude")
	out := log.String()
	if strings.Contains(out, "T0KEN") {
		t.Errorf("import output prints a credential value")
	}
	for _, name := range []string{"single", "double", "split", "escaped"} {
		if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai", "mcps", name+".yaml")); !os.IsNotExist(err) {
			t.Errorf("server %s passes a quoted token and must be left out", name)
		}
		if want := "MCP server " + name + ": left out; args[1]"; !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if got := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "plain.yaml")); !strings.Contains(got, "exec npx mcp-remote 'https://x.example/mcp?page=2'") {
		t.Errorf("a quoted URL without a credential imports unchanged:\n%s", got)
	}
}

func TestImportMCP_URLCredentialNeverEchoedInOutput(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	log := captureLog(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{
  "cmd":    {"command": "pg-mcp", "args": ["postgresql://admin:abc$(PASSW0RD)xyz@db/app"]},
  "tick":   {"command": "pg-mcp", "args": ["postgresql://admin:abc`+"`BACKT1CK`"+`xyz@db/app"]},
  "query":  {"url": "https://x.example/mcp?token=$(T0KCMD)"},
  "prompt": {"url": "https://admin:${input:PR0MPT}@x.example/mcp"}}}`)
	var stderr string
	stdout := captureStdout(t, func() {
		stderr = captureStderr(t, func() { execCLI(t, "import", "claude") })
	})
	out := stdout + stderr + log.String()
	specs := ""
	var specsSb439 strings.Builder
	for _, name := range []string{"cmd", "tick", "query", "prompt"} {
		if data, err := os.ReadFile(filepath.Join(dir, ".agnostic-ai", "mcps", name+".yaml")); err == nil {
			specsSb439.WriteString(string(data))
		}
	}
	specs += specsSb439.String()
	for _, secret := range []string{"PASSW0RD", "BACKT1CK", "T0KCMD", "PR0MPT"} {
		if strings.Contains(out, secret) {
			t.Errorf("import output echoes text from a URL credential")
		}
		if strings.Contains(specs, secret) {
			t.Errorf("a spec keeps text from a URL credential")
		}
	}
}

// The import from the issue: the specs hold references, and sync writes
// them back to the native file instead of the credential.
func TestImportMCP_URLArgsCredentialsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	captureLog(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{
  "pg":{"command":"npx","args":["-y","@modelcontextprotocol/server-postgres","postgresql://admin:PASSW0RD@db:5432/app"]},
  "api":{"url":"https://x.example/mcp?token=T0KEN"}}}`)
	execCLI(t, "import", "claude")
	execCLI(t, "sync", "-t", "claude")
	native := readFile(t, filepath.Join(dir, ".mcp.json"))
	if strings.Contains(native, "PASSW0RD") || strings.Contains(native, "T0KEN") {
		t.Fatal("sync wrote a credential back after import")
	}
	for _, want := range []string{"postgresql://admin:${PG_PASSWORD}@db:5432/app", "https://x.example/mcp?token=${API_TOKEN}"} {
		if !strings.Contains(native, want) {
			t.Errorf(".mcp.json lacks %q:\n%s", want, native)
		}
	}
}

func TestSync_URLArgsRefLeavesServerOutWithNote(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	captureLog(t)
	notes := new(bytes.Buffer)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [zed]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"), "name: gh\ncommand: gh-mcp\nargs: [--token, \"${GH_TOKEN}\"]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "plain.yaml"), "name: plain\ncommand: npx\nargs: [-y, server]\n")
	if out, err := runCLIWithStderr(t, notes, "sync", "-t", "zed"); err != nil {
		t.Fatalf("command: %v\n%s", err, out)
	}
	settings := snapshotEmitted(t, dir)[".zed/settings.json"]
	if strings.Contains(settings, "GH_TOKEN") || strings.Contains(settings, `"gh"`) {
		t.Errorf("zed expands no reference, so gh must be left out:\n%s", settings)
	}
	if !strings.Contains(settings, `"plain"`) {
		t.Errorf("a server without a reference still emits:\n%s", settings)
	}
	if got := notes.String(); !strings.Contains(got, "`args` on 1 mcp has no effect on zed (server gh reads ${GH_TOKEN} in `args`") {
		t.Errorf("no note names the server, field, and variable:\n%s", got)
	}
}

func TestImportUser_CursorURLArgsRefsRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	mcpDir := filepath.Join(source, "mcps")
	writeFile(t, filepath.Join(mcpDir, "gh.yaml"), "name: gh\ncommand: gh-mcp\nargs: [--token, \"${GH_TOKEN}\", \"${workspaceFolder}\", \"${env:workspaceFolder}\"]\n")
	writeFile(t, filepath.Join(mcpDir, "api.yaml"), "name: api\ntype: http\nurl: https://${API_HOST}/mcp\n")
	if _, warnings, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	want := readFile(t, cursorPath)
	for _, form := range []string{`"${env:GH_TOKEN}"`, `"${workspaceFolder}"`, `"${env:workspaceFolder}"`, `"https://${env:API_HOST}/mcp"`} {
		if !strings.Contains(want, form) {
			t.Fatalf("cursor lacks %s:\n%s", form, want)
		}
	}
	if err := os.RemoveAll(mcpDir); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runImportUserTest(); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	if got := readFile(t, filepath.Join(mcpDir, "gh.yaml")); !strings.Contains(got, "- ${GH_TOKEN}") || !strings.Contains(got, "- ${workspaceFolder}") || !strings.Contains(got, "- ${env:workspaceFolder}") {
		t.Errorf("import must read ${env:NAME} back and keep ${workspaceFolder}:\n%s", got)
	}
	if got := readFile(t, filepath.Join(mcpDir, "api.yaml")); !strings.Contains(got, "url: https://${API_HOST}/mcp") {
		t.Errorf("import must read the url reference back:\n%s", got)
	}
	if _, warnings, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("sync after import: %v\n%s", err, warnings)
	}
	if got := readFile(t, cursorPath); got != want {
		t.Errorf("mcp.json changed after import:\n%s\nwant:\n%s", got, want)
	}
}
