package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestT3_PrintsOnlyManualActions(t *testing.T) {
	for _, tc := range []struct{ port, canonical string }{{"", ""}, {"1", "1"}, {"014326", "14326"}, {"65535", "65535"}} {
		args := []string{"t3"}
		first := map[string]any{"name": "Open dashboard", "icon": "configure", "command": "agnostic-ai view --dir ."}
		if tc.port != "" {
			args = append(args, "--preview-port", tc.port)
			addr := "127.0.0.1:" + tc.canonical
			first = map[string]any{
				"name": "Setup health", "icon": "configure",
				"command":    "agnostic-ai serve --addr " + addr,
				"previewUrl": "http://" + addr + "/?view=health", "autoOpenPreview": false,
			}
		}
		want := map[string]any{"$schema": "https://t3.codes/schema/t3.json", "scripts": []any{
			first,
			map[string]any{"name": "Validate configuration", "icon": "test", "command": "agnostic-ai validate"},
			map[string]any{"name": "Check generated files", "icon": "lint", "command": "agnostic-ai sync --check"},
		}}
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%v: got %s, error %v, want %v", args, out, err, want)
		}
	}
}

func t3Scripts(t *testing.T, args ...string) []any {
	t.Helper()
	out, err := runCLI(t, append([]string{"t3"}, args...)...)
	var file struct{ Scripts []any }
	if err == nil {
		err = json.Unmarshal([]byte(out), &file)
	}
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return file.Scripts
}

func TestT3_WorktreeSetupAddsOneSetupAction(t *testing.T) {
	setup := map[string]any{
		"name": "Sync generated files", "icon": "configure", "command": "agnostic-ai sync --keep-edits --quiet",
		"runOnWorktreeCreate": true, "async": false,
	}
	for _, preview := range [][]string{nil, {"--preview-port", "14326"}} {
		manual := t3Scripts(t, preview...)
		got := t3Scripts(t, append([]string{"--worktree-setup"}, preview...)...)
		if want := append(slices.Clone(manual), any(setup)); !reflect.DeepEqual(got, want) {
			t.Errorf("%v: got %v, want %v", preview, got, want)
		}
		for _, script := range manual {
			for _, key := range []string{"runOnWorktreeCreate", "runOnSettle", "stopOnSettle", "async"} {
				if _, ok := script.(map[string]any)[key]; ok {
					t.Errorf("%v: manual action %v sets %s", preview, script, key)
				}
			}
		}
	}
}

// T3 Code drops the whole file when one entry has a key or icon outside its schema.
// The names mirror packages/contracts/src/t3ProjectFile.ts at pingdotgg/t3code@8b22afac.
// T3 matches keys exactly, so the test compares names instead of decoding into a struct.
func TestT3_OutputUsesOnlyT3SchemaKeysAndIcons(t *testing.T) {
	rootKeys := []string{
		"$schema", "iconPath", "defaultThreadEnvMode", "worktreeSubmodules", "ignoreRepositories",
		"worktreeLayout", "worktreeSparsePatternsPath", "scripts",
	}
	text := []string{"name", "command", "icon", "previewUrl"}
	flags := []string{"runOnWorktreeCreate", "runOnSettle", "stopOnSettle", "async", "autoOpenPreview"}
	icons := []any{"play", "test", "lint", "configure", "build", "debug"}
	for _, args := range [][]string{
		{"t3"}, {"t3", "--preview-port", "14326"}, {"t3", "--worktree-setup"},
		{"t3", "--worktree-setup", "--preview-port", "14326"},
	} {
		out, err := runCLI(t, args...)
		var file map[string]any
		if err == nil {
			err = json.Unmarshal([]byte(out), &file)
		}
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		for key := range file {
			if !slices.Contains(rootKeys, key) {
				t.Errorf("%v: unknown root key %q", args, key)
			}
		}
		scripts, _ := file["scripts"].([]any)
		if file["$schema"] != "https://t3.codes/schema/t3.json" || len(scripts) == 0 || len(scripts) > 50 {
			t.Errorf("%v: schema %v with %d scripts", args, file["$schema"], len(scripts))
		}
		names := map[string]bool{}
		for _, entry := range scripts {
			script, _ := entry.(map[string]any)
			for key, value := range script {
				_, isText := value.(string)
				_, isFlag := value.(bool)
				known := isText && slices.Contains(text, key) || isFlag && slices.Contains(flags, key)
				if !known {
					t.Errorf("%v: %v has unknown or mistyped key %q", args, script["name"], key)
				}
				if isText && strings.TrimSpace(value.(string)) == "" {
					t.Errorf("%v: %v has an empty %s", args, script["name"], key)
				}
			}
			name, _ := script["name"].(string)
			if _, ok := script["command"].(string); name == "" || !ok || names[strings.ToLower(name)] {
				t.Errorf("%v: missing or repeated name or command in %v", args, script)
			}
			names[strings.ToLower(name)] = true
			if icon, ok := script["icon"]; ok && !slices.Contains(icons, icon) {
				t.Errorf("%v: %s has unknown icon %v", args, name, icon)
			}
			if _, ok := script["async"]; ok && script["runOnWorktreeCreate"] != true {
				t.Errorf("%v: %s sets async without runOnWorktreeCreate", args, name)
			}
			if _, ok := script["autoOpenPreview"]; ok && script["previewUrl"] == nil {
				t.Errorf("%v: %s sets autoOpenPreview without previewUrl", args, name)
			}
		}
	}
}

func TestT3_InvalidPortsReturnFlagErrorsWithoutOutput(t *testing.T) {
	for _, flag := range []string{
		"--preview-port", "--preview-port=", "--preview-port=0", "--preview-port=-1",
		"--preview-port=+1", "--preview-port=65536", "--preview-port=1.5", "--preview-port=0x20",
		"--preview-port= 42", "--preview-port=localhost:42", "--preview-port=42;echo",
	} {
		for _, args := range [][]string{{"t3", flag}, {"t3", "--worktree-setup", flag}} {
			root := NewRootCmd("test")
			var out bytes.Buffer
			root.SetOut(&out)
			_, err := Execute(t.Context(), root, args)
			if errs.CodeOf(err) != errs.CodeFlagConflict || out.Len() != 0 {
				t.Errorf("%q: error %v, output %q", args, err, out.String())
			}
		}
	}
	if out, err := runCLI(t, "t3", "file"); err == nil || out != "" {
		t.Errorf("unexpected positional argument: %v, %q", err, out)
	}
}

func TestT3_ReportsWriteErrors(t *testing.T) {
	root := NewRootCmd("test")
	root.SetOut(failingWriter{})
	if _, err := Execute(t.Context(), root, []string{"t3"}); err == nil || !strings.Contains(err.Error(), "broken pipe") {
		t.Errorf("write error = %v", err)
	}
}

func TestT3_DashboardOpensAndReusesEachCheckout(t *testing.T) {
	a, b := realDir(t), realDir(t)
	for _, dir := range []string{a, b} {
		writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\nbuiltins: []\n")
	}
	ports := freeLoopbackAddrs(t, 2)
	servers := map[string]*viewServer{}
	for _, tc := range []struct {
		dir     string
		port    string
		message string
	}{{a, ports[0], "Serving"}, {b, ports[1], "Serving"}, {a, ports[0], "Using"}} {
		testutil.Chdir(t, tc.dir)
		opened, output, err := runViewOnPorts(t, ports, servers, "--dir", ".")
		want := "http://" + tc.port + "/"
		if err != nil || opened != want || !strings.Contains(output, tc.message+" agnostic-ai at "+want) {
			t.Errorf("from %s: opened %q, output %q, error %v", tc.dir, opened, output, err)
		}
		servers[tc.port] = &viewServer{OK: true, Root: tc.dir, UI: true}
	}
}
