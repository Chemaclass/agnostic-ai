package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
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

func TestT3_InvalidPortsReturnFlagErrorsWithoutOutput(t *testing.T) {
	for _, flag := range []string{
		"--preview-port", "--preview-port=", "--preview-port=0", "--preview-port=-1",
		"--preview-port=+1", "--preview-port=65536", "--preview-port=1.5", "--preview-port=0x20",
		"--preview-port= 42", "--preview-port=localhost:42", "--preview-port=42;echo",
	} {
		root := NewRootCmd("test")
		var out bytes.Buffer
		root.SetOut(&out)
		_, err := Execute(t.Context(), root, []string{"t3", flag})
		if errs.CodeOf(err) != errs.CodeFlagConflict || out.Len() != 0 {
			t.Errorf("%q: error %v, output %q", flag, err, out.String())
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
