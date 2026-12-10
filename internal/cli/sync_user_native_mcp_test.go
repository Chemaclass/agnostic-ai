package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func TestSyncUser_NewNativeMCPFilesRestoreUserBytes(t *testing.T) {
	for _, target := range []string{"junie", "cline", "windsurf"} {
		t.Run(target, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			path := filepath.Join(home, ".junie", "mcp", "mcp.json")
			switch target {
			case "cline":
				t.Setenv("CLINE_DIR", filepath.Join(home, "cline-config"))
				path = filepath.Join(home, "cline-config", "data", "settings", "cline_mcp_settings.json")
			case "windsurf":
				path = filepath.Join(home, ".config", "devin", "mcp_config.json")
				if runtime.GOOS == "windows" {
					path = filepath.Join(home, "AppData", "Roaming", "devin", "mcp_config.json")
				}
			}
			specPath := filepath.Join(source, "mcps", "docs.yaml")
			mcp := "name: docs\ntype: http\nurl: https://example.test/mcp\n"
			if target == "junie" {
				mcp += "timeout: 2000\noauth: {clientId: example, callbackPort: 8234}\n"
			} else {
				mcp += "disabled: true\n"
			}
			writeFile(t, specPath, mcp)
			before := "{  \"manual\": true, \"mcpServers\": { \"mine\": {\"command\": \"echo\"} } }\n"
			writeFile(t, path, before)
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, warnings, err := runUserAgentTest("--only", target); err != nil {
				t.Fatalf("sync: %v\n%s", err, warnings)
			}
			doc := readUserJSON(t, path)
			servers, _ := doc["mcpServers"].(map[string]any)
			server, _ := servers["docs"].(map[string]any)
			if len(servers) != 2 || doc["manual"] != true || server["url"] != "https://example.test/mcp" {
				t.Fatalf("MCP file = %v", doc)
			}
			switch target {
			case "junie":
				oauth, _ := server["oauth"].(map[string]any)
				if server["type"] != "http" || server["timeout"] != float64(2000) || oauth["callbackPort"] != float64(8234) {
					t.Errorf("Junie server = %v", server)
				}
			case "cline":
				if server["type"] != "streamableHttp" || server["disabled"] != true {
					t.Errorf("Cline server = %v", server)
				}
			case "windsurf":
				if server["transport"] != "http" || server["disabled"] != true {
					t.Errorf("Devin CLI server = %v", server)
				}
			}
			if _, _, err := runUserAgentTest("--only", target, "--check"); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(specPath); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runUserAgentTest("--only", target); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, path); got != before {
				t.Errorf("after remove = %q, want %q", got, before)
			}
			if info, err := os.Stat(path); err != nil {
				t.Fatal(err)
			} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Errorf("file mode = %v, want 0600", info.Mode().Perm())
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			writeFile(t, specPath, mcp)
			if _, _, err := runUserAgentTest("--only", target); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(path); err != nil {
				t.Fatal(err)
			} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Errorf("new file mode = %v, want 0600", info.Mode().Perm())
			}
			if err := os.Remove(specPath); err != nil {
				t.Fatal(err)
			}
			if _, _, err := runUserAgentTest("--only", target); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("new file after remove: %v, want no file", err)
			}
		})
	}
}

func TestImportUser_NewNativeMCPFilesRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		target string
		server string
		field  string
	}{
		{"junie", `{"type":"http","url":"https://example.test/mcp","timeout":2000,"oauth":{"clientId":"example","callbackPort":8234}}`, "callbackPort: 8234"},
		{"cline", `{"transport":{"type":"streamableHttp","url":"https://example.test/mcp"},"disabled":true}`, "type: http"},
		{"windsurf", `{"transport":"sse","url":"https://example.test/mcp","disabled":true}`, "type: sse"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			path := userTargets[tc.target].mcpPath(home)
			doc := `{"mcpServers":{"docs":` + tc.server + "}}\n"
			writeFile(t, path, doc)
			if _, warnings, err := runImportUserTest(tc.target); err != nil {
				t.Fatalf("import: %v\n%s", err, warnings)
			}
			if got := readFile(t, filepath.Join(source, "mcps", "docs.yaml")); !strings.Contains(got, tc.field) {
				t.Errorf("imported spec = %q, want %q", got, tc.field)
			}
			if _, warnings, err := runUserAgentTest("--only", tc.target); err != nil {
				t.Fatalf("sync: %v\n%s", err, warnings)
			}
			if got := readFile(t, path); got != doc {
				t.Errorf("sync changed native JSON = %q, want %q", got, doc)
			}
			if _, _, err := runUserAgentTest("--only", tc.target, "--check"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestClineUserMCP_ResolvesFileAndDataOverrides(t *testing.T) {
	home, _ := userAgentTestHome(t)
	data := filepath.Join(home, "cline-data")
	file := filepath.Join(home, "custom-mcp.json")
	t.Setenv("CLINE_DIR", filepath.Join(home, "cline-config"))
	t.Setenv("CLINE_DATA_DIR", data)
	t.Setenv("CLINE_MCP_SETTINGS_PATH", file)
	g := userTargets["cline"]
	if got := g.mcpPath(home); got != file {
		t.Errorf("mcp path = %q, want %q", got, file)
	}
	t.Setenv("CLINE_MCP_SETTINGS_PATH", "")
	want := filepath.Join(data, "settings", "cline_mcp_settings.json")
	if got := g.mcpPath(home); got != want {
		t.Errorf("mcp path = %q, want %q", got, want)
	}
	t.Setenv("CLINE_DATA_DIR", "relative")
	if err := g.rootError("cline"); err == nil || !strings.Contains(err.Error(), "CLINE_DATA_DIR") {
		t.Errorf("relative data override error = %v", err)
	}
}

func TestDevinUserMCP_ResolvesPlatformConfigPaths(t *testing.T) {
	home, _ := userAgentTestHome(t)
	xdg := filepath.Join(home, "config")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	g := userTargets["windsurf"]
	for _, platform := range []string{"darwin", "linux", "windows"} {
		want := filepath.Join(xdg, "devin", "mcp_config.json")
		if platform == "windows" {
			want = filepath.Join(home, "AppData", "Roaming", "devin", "mcp_config.json")
		}
		if got := g.pathForOS(home, g.mcp.path, platform, os.Getenv); got != want {
			t.Errorf("%s path = %q, want %q", platform, got, want)
		}
	}
}

func TestImportUser_NativeMCPOAuthCredentialsStayInUserFiles(t *testing.T) {
	for _, tc := range []struct {
		target string
		server string
		field  string
	}{
		{"cline", `{"transport":{"type":"streamableHttp","url":"https://example.test/mcp"},"oauth":{"tokens":{"access_token":"fixture"}}}`, "oauth"},
		{"cline", `{"type":"streamableHttp","url":"https://example.test/mcp","oauthClient":{"clientId":"example","clientSecret":"fixture"}}`, "oauthClient.clientSecret"},
		{"windsurf", `{"transport":"http","url":"https://example.test/mcp","oauthClientSecret":"fixture"}`, "oauthClientSecret"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			path := userTargets[tc.target].mcpPath(home)
			doc := `{"mcpServers":{"docs":` + tc.server + "}}\n"
			writeFile(t, path, doc)
			if _, warnings, err := runImportUserTest(tc.target); err != nil {
				t.Fatalf("import: %v\n%s", err, warnings)
			} else if !strings.Contains(warnings, tc.field) || strings.Contains(warnings, "fixture") {
				t.Errorf("import warning = %q", warnings)
			}
			if _, err := os.Stat(filepath.Join(source, "mcps", "docs.yaml")); !os.IsNotExist(err) {
				t.Errorf("credential-bearing server was imported: %v", err)
			}
			if got := readFile(t, path); got != doc {
				t.Errorf("import changed native file: %q, want %q", got, doc)
			}
		})
	}
}

func TestSyncUser_JunieHomeMCPOmitsDisabledServer(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := filepath.Join(home, ".junie", "mcp", "mcp.json")
	specPath := filepath.Join(source, "mcps", "docs.yaml")
	writeFile(t, specPath, userDocsMCP+"disabled: true\n")
	if _, warnings, err := runUserAgentTest("--only", "junie"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("disabled Junie MCP produced a native file: %v", err)
	}

	writeFile(t, specPath, userDocsMCP)
	if _, _, err := runUserAgentTest("--only", "junie"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	writeFile(t, specPath, userDocsMCP+"disabled: true\n")
	if _, _, err := runUserAgentTest("--only", "junie"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("disabling a managed server left a native file: %v", err)
	}
}

func TestNewNativeUserMCP_RejectsChangesSinceReadingFile(t *testing.T) {
	for _, target := range []string{"cline", "junie", "windsurf"} {
		t.Run(target, func(t *testing.T) {
			home, source := userAgentTestHome(t)
			g := userTargets[target]
			path := g.mcpPath(home)
			writeFile(t, path, `{"mcpServers":{"mine":{"command":"before"}}}`)
			bundle := spec.Bundle{MCPs: []spec.Entry{{Name: "docs", Meta: map[string]any{"command": "echo"}}}}
			plan := newUserPlan(home, source, runtime.GOOS, []string{target}, nil, bundle, userState{}, nil, io.Discard, "silent", adapters.DiscardNotes)
			plan.current = target
			if err := plan.planMCP(target, g); err != nil {
				t.Fatal(err)
			}
			updated := `{"mcpServers":{"mine":{"command":"after"}}}`
			writeFile(t, path, updated)
			if _, err := applyUserChanges(plan.writes, nil, false, nil); err == nil || !strings.Contains(err.Error(), "changed while sync ran") {
				t.Errorf("apply after the native file changed = %v", err)
			}
			if got := readFile(t, path); got != updated {
				t.Errorf("sync changed the updated file: %q, want %q", got, updated)
			}
		})
	}
}

func TestSyncUser_ClineMCPSpecTimeoutUsesSeconds(t *testing.T) {
	home, source := userAgentTestHome(t)
	writeFile(t, filepath.Join(source, "mcps", "base.yaml"), "name: base\ncommand: echo\ntimeout: 15000\n")
	writeFile(t, filepath.Join(source, "mcps", "override.yaml"), "name: override\ncommand: echo\ntimeout: 15000\nx-cline:\n  timeout: 7.25\n")
	path := userTargets["cline"].mcpPath(home)
	manual := `"manual": { "command":"echo", "timeout": 35 }`
	writeFile(t, path, `{"mcpServers":{"base":{"command":"echo","timeout":15000},`+manual+"}}\n")
	state, err := json.Marshal(userState{
		Version:  userStateVersion,
		MCPPaths: map[string]string{"cline": path},
		MCP:      map[string]map[string]any{"cline": {"mcpServers.base": map[string]any{"command": "echo", "timeout": 15000}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, "state", "global.json"), string(state))
	if _, _, err := runUserAgentTest("--only", "cline"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.Contains(got, manual) {
		t.Errorf("sync changed the unmanaged server: %q", got)
	}
	for name, want := range map[string]float64{"base": 15, "override": 7.25} {
		if got := mcpTimeoutIn(t, path, "mcpServers", name); got != want {
			t.Errorf("%s timeout = %v, want %g seconds", name, got, want)
		}
	}
}

func TestImportUser_ClineMCPTimeoutRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	path := userTargets["cline"].mcpPath(home)
	initial := `{
  "mcpServers": {
    "local": {"command":"echo", "timeout":15},
    "remote": {"transport":{"type":"streamableHttp","url":"https://example.test/mcp"}, "disabled":true, "timeout":7.125},
    "precise": {"command":"echo", "timeout":7.1234}
  }
}
`
	writeFile(t, path, initial)
	if _, _, err := runImportUserTest("cline"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"local":   {"timeout: 15000\n"},
		"remote":  {"timeout: 7125\n"},
		"precise": {"timeout: 7123\n", "x-cline:\n", "timeout: 7.1234\n"},
	} {
		spec := readFile(t, filepath.Join(source, "mcps", name+".yaml"))
		for _, field := range want {
			if !strings.Contains(spec, field) {
				t.Errorf("%s spec = %q, want %q", name, spec, field)
			}
		}
	}

	if _, _, err := runUserAgentTest("--only", "cline"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != initial {
		t.Errorf("sync changed native bytes: %q, want %q", got, initial)
	}
	if _, _, err := runUserAgentTest("--only", "cline", "--check"); err != nil {
		t.Fatal(err)
	}
}
