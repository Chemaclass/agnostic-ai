package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportUser_LeavesOutServersWithCredentials(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {
  "flag": {"command": "x", "args": ["--api-key", "GL0BALKEY"]},
  "env": {"command": "x", "env": {"NODE_ENV": "production", "GITHUB_TOKEN": "GL0BALENV"}},
  "auth": {"url": "https://h/mcp", "headers": {"Authorization": "Bearer GL0BALHDR"}},
  "plainenv": {"command": "x", "env": {"NODE_ENV": "production"}},
  "plainhdr": {"url": "https://h/mcp", "headers": {"X-Region": "eu"}},
  "shell": {"command": "sh", "args": ["-c", "TOKEN=GL0BALSH exec srv"]},
  "ok": {"command": "y", "args": ["--port", "8080"]}}}`+"\n")
	out, warnings, err := runImportUserTest("cursor")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	for _, secret := range []string{"GL0BALKEY", "GL0BALSH", "GL0BALENV", "GL0BALHDR"} {
		if strings.Contains(out+warnings, secret) {
			t.Errorf("import --scope user prints a credential value:\n%s%s", out, warnings)
		}
	}
	for name, field := range map[string]string{"flag": "args[1]", "env": "env.GITHUB_TOKEN", "auth": "headers.Authorization", "shell": "args[1]"} {
		if _, err := os.Stat(filepath.Join(source, "mcps", name+".yaml")); !os.IsNotExist(err) {
			t.Errorf("server %s holds a literal credential and must stay out of the home", name)
		}
		if want := "skipped MCP server " + name + ": left out; " + field + " holds a credential import cannot rewrite; add it under local/mcps"; !strings.Contains(warnings, want) {
			t.Errorf("warnings lack %q:\n%s", want, warnings)
		}
	}
	for _, name := range []string{"ok", "plainenv", "plainhdr"} {
		if _, err := os.Stat(filepath.Join(source, "mcps", name+".yaml")); err != nil {
			t.Errorf("server %s has no credential and is imported: %v\n%s", name, err, warnings)
		}
	}
}

func TestImportUser_CredentialKeysAndReferenceValues(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {
  "pg": {"command": "x", "env": {"PGPASSWORD": "GL0BALPGPW"}},
  "notion": {"command": "x", "env": {"OPENAPI_MCP_HEADERS": "{\"Authorization\": \"Bearer ntn_GL0BALNOTION\"}"}},
  "ref": {"url": "https://h/mcp", "headers": {"Authorization": "Bearer ${env:GH_TOKEN}", "X-Token": "token ${env:X_TOKEN}"}},
  "paths": {"command": "x", "env": {"PWD": "/home/u", "PORT": "8080", "NODE_ENV": "production"}}}}`+"\n")
	out, warnings, err := runImportUserTest("cursor")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	for _, secret := range []string{"GL0BALPGPW", "GL0BALNOTION"} {
		if strings.Contains(out+warnings, secret) {
			t.Errorf("import --scope user prints a credential value:\n%s%s", out, warnings)
		}
	}
	for name, field := range map[string]string{"pg": "env.PGPASSWORD", "notion": "env.OPENAPI_MCP_HEADERS"} {
		if _, err := os.Stat(filepath.Join(source, "mcps", name+".yaml")); !os.IsNotExist(err) {
			t.Errorf("server %s holds a literal credential and must stay out of the home", name)
		}
		if want := "skipped MCP server " + name + ": left out; " + field + " holds a credential"; !strings.Contains(warnings, want) {
			t.Errorf("warnings lack %q:\n%s", want, warnings)
		}
	}
	for _, name := range []string{"ref", "paths"} {
		if _, err := os.Stat(filepath.Join(source, "mcps", name+".yaml")); err != nil {
			t.Errorf("server %s holds no literal credential and is imported: %v\n%s", name, err, warnings)
		}
	}
}

func TestImportUser_FinalCredentialKeys(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {
  "openai": {"command": "x", "env": {"OPENAI_KEY": "GL0BALOAI1"}},
  "auth": {"command": "x", "env": {"X_AUTH": "GL0BALAUTH"}},
  "headers": {"command": "x", "env": {"MCP_HEADERS": "X-Api-Key: GL0BALHDR1"}},
  "sorted": {"command": "x", "env": {"SORT_KEY": "name", "MODE": "streamable-http"}}}}`+"\n")
	out, warnings, err := runImportUserTest("cursor")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	for _, secret := range []string{"GL0BALOAI1", "GL0BALAUTH", "GL0BALHDR1"} {
		if strings.Contains(out+warnings, secret) {
			t.Errorf("import --scope user prints a credential value:\n%s%s", out, warnings)
		}
	}
	for name, field := range map[string]string{"openai": "env.OPENAI_KEY", "auth": "env.X_AUTH", "headers": "env.MCP_HEADERS"} {
		if _, err := os.Stat(filepath.Join(source, "mcps", name+".yaml")); !os.IsNotExist(err) {
			t.Errorf("server %s holds a literal credential and must stay out of the home", name)
		}
		if want := "skipped MCP server " + name + ": left out; " + field + " holds a credential"; !strings.Contains(warnings, want) {
			t.Errorf("warnings lack %q:\n%s", want, warnings)
		}
	}
	if _, err := os.Stat(filepath.Join(source, "mcps", "sorted.yaml")); err != nil {
		t.Errorf("a server without a credential is imported: %v\n%s", err, warnings)
	}
}
