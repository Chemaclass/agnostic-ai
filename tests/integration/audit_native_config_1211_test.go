package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/text/encoding/unicode"
)

func auditNativeConfigProject(t *testing.T, target string) (string, func(...string) (string, error)) {
	t.Helper()
	binary := builtBinary(t)
	dir := t.TempDir()
	writeProjectFile(t, dir, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\nbuiltins: []\n")
	return dir, func(args ...string) (string, error) {
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "AGNOSTIC_AI_NO_UPDATE_CHECK=1")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
}

func runAuditNativeConfig(t *testing.T, command func(...string) (string, error), args ...string) {
	t.Helper()
	if out, err := command(args...); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func TestAuditNativeConfig_FactoryHookPolicyAndEncoding(t *testing.T) {
	const path = ".factory/hooks.json"
	const handler = `"SessionStart":[{"hooks":[{"type":"command","command":"fixture-marker"}]}]`
	for _, tc := range []struct {
		name, body string
		disabled   bool
		command    bool
	}{
		{"plain false", `{"hooksDisabled":false,` + handler + `}`, false, true},
		{"commented true", "// fixture policy\n" + `{"hooksDisabled":true,` + handler + `,}`, true, true},
		{"UTF-8 BOM", "\xef\xbb\xbf" + `{"hooksDisabled":false,` + handler + `}`, false, true},
		{"policy only", `{"hooksDisabled":true}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, command := auditNativeConfigProject(t, "factory")
			writeProjectFile(t, dir, path, tc.body)
			runAuditNativeConfig(t, command, "import", "factory")
			runAuditNativeConfig(t, command, "sync")
			runAuditNativeConfig(t, command, "sync", "--check")
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(path))); err != nil {
				t.Fatal(err)
			}
			runAuditNativeConfig(t, command, "sync")
			runAuditNativeConfig(t, command, "sync", "--check")
			runAuditNativeConfig(t, command, "lint")
			var got map[string]any
			body := readProjectFile(t, dir, path)
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatal(err)
			}
			if got["hooksDisabled"] != tc.disabled || strings.Contains(body, "fixture-marker") != tc.command {
				t.Errorf("unexpected native output: %s", body)
			}
			if _, err := os.Stat(filepath.Join(dir, ".factory", "settings.json")); !os.IsNotExist(err) {
				t.Errorf("hook policy unexpectedly appeared in general settings: %v", err)
			}
		})
	}
}

func TestAuditNativeConfig_KiroOAuthIssuer(t *testing.T) {
	const issuer = "https://auth.example.test"
	dir, command := auditNativeConfigProject(t, "kiro")
	const nativePath = ".kiro/settings/mcp.json"
	writeProjectFile(t, dir, nativePath, `{"mcpServers":{"docs":{"url":"https://example.test/mcp","oauth":{"mode":"client-credentials","clientId":"fixture","issuer":"`+issuer+`"}}}}`)
	runAuditNativeConfig(t, command, "import", "kiro")
	writeProjectFile(t, dir, ".agnostic-ai/agents/reader.md", "---\nname: reader\ndescription: Check the project docs.\nmcpServers: [docs]\n---\nRead the docs.\n")
	runAuditNativeConfig(t, command, "sync")
	runAuditNativeConfig(t, command, "sync", "--check")
	for _, output := range []string{nativePath, ".kiro/agents/reader.md"} {
		if got := readProjectFile(t, dir, output); !strings.Contains(got, issuer) {
			t.Errorf("issuer missing at %s: %s", output, got)
		}
	}
}

func TestAuditNativeConfig_VibeProjectEncoding(t *testing.T) {
	const source = "active_model = 'devstral'\n"
	le, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().String(source)
	if err != nil {
		t.Fatal(err)
	}
	be, err := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewEncoder().String(source)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"UTF-8": source, "UTF-8 BOM": "\xef\xbb\xbf" + source, "UTF-16LE": le, "UTF-16BE": be} {
		t.Run(name, func(t *testing.T) {
			dir, command := auditNativeConfigProject(t, "vibe")
			const path = ".vibe/config.toml"
			writeProjectFile(t, dir, path, data)
			runAuditNativeConfig(t, command, "import", "vibe")
			if got := readProjectFile(t, dir, path); got != data {
				t.Error("import changed the source encoding")
			}
			runAuditNativeConfig(t, command, "sync")
			runAuditNativeConfig(t, command, "sync", "--check")
			if got := readProjectFile(t, dir, path); !strings.Contains(got, `active_model = "devstral"`) {
				t.Errorf("model did not survive import and sync: %s", got)
			}
		})
	}
}

func TestAuditNativeConfig_DevinSessionTitle(t *testing.T) {
	dir, command := auditNativeConfigProject(t, "windsurf")
	const path = ".devin/hooks.v1.json"
	writeProjectFile(t, dir, path, `{"SessionTitle":[{"matcher":"","hooks":[{"type":"command","command":"fixture-marker"}]}]}`)
	for _, args := range [][]string{{"import", "windsurf"}, {"validate"}, {"sync"}, {"sync", "--check"}} {
		runAuditNativeConfig(t, command, args...)
	}
	if got := readProjectFile(t, dir, path); !strings.Contains(got, `"SessionTitle"`) || !strings.Contains(got, `"command": "fixture-marker"`) {
		t.Errorf("SessionTitle command missing: %s", got)
	}
}

func TestAuditNativeConfig_CursorEnvironmentName(t *testing.T) {
	for _, name := range []string{"Workspace fixture", ""} {
		t.Run(name, func(t *testing.T) {
			dir, command := auditNativeConfigProject(t, "cursor")
			const path = ".cursor/environment.json"
			want := map[string]string{"install": "fixture-marker", "platform": "ubuntu"}
			if name != "" {
				want["name"] = name
			}
			original, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			writeProjectFile(t, dir, path, string(original))
			runAuditNativeConfig(t, command, "import", "cursor")
			spec := readProjectFile(t, dir, ".agnostic-ai/environments/cursor.yaml")
			if !strings.HasPrefix(spec, "name: cursor\n") || strings.Contains(spec, "x-cursor:") != (name != "") {
				t.Errorf("unexpected imported spec: %s", spec)
			}
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(path))); err != nil {
				t.Fatal(err)
			}
			runAuditNativeConfig(t, command, "sync")
			runAuditNativeConfig(t, command, "sync", "--check")
			var got map[string]string
			if err := json.Unmarshal([]byte(readProjectFile(t, dir, path)), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("environment = %v, want %v", got, want)
			}
		})
	}
}

func TestAuditNativeConfig_ContinueMCPTimeout(t *testing.T) {
	for _, tc := range []struct {
		name, timeout string
		invalid       bool
	}{
		{"omitted", "", false}, {"fractional", "0.5", false}, {"positive", "15000", false},
		{"zero", "0", true}, {"negative", "-1", true}, {"string", "'42'", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, command := auditNativeConfigProject(t, "continue")
			body := "name: docs\ncommand: fixture-marker\n"
			if tc.timeout != "" {
				body += "x-continue:\n  connectionTimeout: " + tc.timeout + "\n"
			}
			writeProjectFile(t, dir, ".agnostic-ai/mcps/docs.yaml", body)
			const path = ".continue/mcpServers/docs.yaml"
			if tc.invalid {
				if out, err := command("sync"); err == nil || !strings.Contains(out, "connectionTimeout must be a positive finite number") {
					t.Errorf("sync: %v\n%s", err, out)
				}
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(path))); !os.IsNotExist(err) {
					t.Errorf("invalid block left output: %v", err)
				}
				return
			}
			runAuditNativeConfig(t, command, "sync")
			runAuditNativeConfig(t, command, "sync", "--check")
			if got := readProjectFile(t, dir, path); strings.Contains(got, "connectionTimeout:") != (tc.timeout != "") || (tc.timeout != "" && !strings.Contains(got, "connectionTimeout: "+tc.timeout)) {
				t.Errorf("unexpected timeout in: %s", got)
			}
		})
	}
}
