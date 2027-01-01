package adapters

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/adaptertest"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func transportServer(kind string, extra map[string]any) spec.Entry {
	meta := map[string]any{"type": kind}
	if kind == "stdio" || kind == "local" {
		meta["command"] = "server-command"
	} else {
		meta["url"] = "https://server.example/mcp"
	}
	maps.Copy(meta, extra)
	return spec.Entry{Kind: spec.KindMCP, Name: "server", Path: "mcps/server.yaml", Meta: meta}
}

// transportConfig gives target the settings it needs to write servers.
func transportConfig(target string) (*config.Config, []spec.Entry) {
	cfg := &config.Config{Targets: []string{target}}
	switch target {
	case "codebuddy":
		cfg.Outputs = map[string]config.Output{target: {RootMCPFile: ".mcp.json"}}
	case "goose":
		cfg.Outputs = map[string]config.Output{target: {MCPFile: ".agents/plugins/servers/.mcp.json"}}
	case "ellipsis":
		return cfg, []spec.Entry{{Kind: spec.KindSettings, Name: "shared", Path: "settings/shared.yaml", Meta: map[string]any{
			"x-ellipsis": map[string]any{"environment": map[string]any{"name": "env", "repository": map[string]any{"name": "repo"}}},
		}}}
	}
	return cfg, nil
}

// emitTransport syncs one server to target and returns the written files,
// whether the read summary leaves the server out, and the notes.
func emitTransport(t *testing.T, target string, server spec.Entry) (string, bool, string, error) {
	t.Helper()
	testutil.TempCwd(t)
	a, err := Resolve(target)
	if err != nil {
		t.Fatal(err)
	}
	notes, buf := adaptertest.NewNotes()
	sess := NewSession(notes)
	cfg, extra := transportConfig(target)
	sess.StartCapture()
	err = EmitWithProvenance(sess, a, spec.NewBundle(append(extra, server)), cfg, false)
	var out strings.Builder
	for _, f := range sess.StopCapture() {
		out.WriteString("== " + f.Path + "\n" + f.Content)
	}
	notes.FlushCoverageNotes()
	return out.String(), notes.OmittedEntry(target, spec.KindMCP, server.Name), buf.String(), err
}

func writesServer(files string) bool {
	return strings.Contains(files, "server-command") || strings.Contains(files, "server.example")
}

func TestMCPTransport_OtherNamesWriteTheSameEntry(t *testing.T) {
	var written []string
	for _, target := range Names() {
		for name, portable := range map[string]string{"local": "stdio", "streamable-http": "http", "remote": "http"} {
			want, _, wantNotes, err := emitTransport(t, target, transportServer(portable, nil))
			if err != nil {
				t.Errorf("%s: %s: %v", target, portable, err)
				continue
			}
			if writesServer(want) {
				written = append(written, target)
			}
			got, _, notes, err := emitTransport(t, target, transportServer(name, nil))
			if err != nil || got != want || notes != wantNotes {
				t.Errorf("%s: type: %s must write what type: %s writes (err %v)\n%s%s\nwant:\n%s%s", target, name, portable, err, got, notes, want, wantNotes)
			}
		}
	}
	for _, target := range []string{"codebuddy", "codex", "ellipsis", "goose", "kilo", "opencode", "qoder", "zed"} {
		if !slices.Contains(written, target) {
			t.Errorf("%s wrote no server, so this test does not check it", target)
		}
	}
}

func TestMCPTransport_OtherNamesWriteTheSameUserEntry(t *testing.T) {
	render := func(target, kind string) (any, string) {
		t.Helper()
		notes, buf := adaptertest.NewNotes()
		mcps := []spec.Entry{transportServer(kind, nil)}
		servers, _, err := CheckedUserMCPServers(target, mcps, notes)
		if err != nil {
			t.Errorf("%s: %s: %v", target, kind, err)
		}
		tables, _ := UserMCPServerTables(target, mcps, notes)
		records, err := UserMCPArrayRecords(target, mcps, notes)
		if err != nil {
			t.Errorf("%s: %s: %v", target, kind, err)
		}
		notes.FlushCoverageNotes()
		return []any{servers, tables, records}, buf.String()
	}
	var written []string
	for _, target := range Names() {
		for name, portable := range map[string]string{"local": "stdio", "streamable-http": "http", "remote": "http"} {
			want, wantNotes := render(target, portable)
			if writesServer(fmt.Sprint(want)) {
				written = append(written, target)
			}
			if got, notes := render(target, name); !reflect.DeepEqual(got, want) || notes != wantNotes {
				t.Errorf("%s: type: %s must write what type: %s writes\n%v%s\nwant:\n%v%s", target, name, portable, got, notes, want, wantNotes)
			}
		}
	}
	for _, target := range []string{"cline", "codex", "gemini", "grok", "kimi", "openhands", "pi", "vibe"} {
		if !slices.Contains(written, target) {
			t.Errorf("%s wrote no server, so this test does not check it", target)
		}
	}
}

func TestMCPTransport_NativeNameStaysAsWritten(t *testing.T) {
	for _, target := range []string{"amp", "antigravity", "continue", "grok", "pi", "vibe", "warp", "zed"} {
		server := transportServer("http", map[string]any{"x-" + target: map[string]any{"type": "streamable-http"}})
		if files, _, _, err := emitTransport(t, target, server); err != nil || !strings.Contains(files, "streamable-http") {
			t.Errorf("%s: want the native type as written (err %v):\n%s", target, err, files)
		}
	}
}

func TestMCPTransport_LeavesTheSpecAsItIs(t *testing.T) {
	server := transportServer("remote", nil)
	if _, _, _, err := emitTransport(t, "zed", server); err != nil {
		t.Fatal(err)
	}
	if server.Meta["type"] != "remote" {
		t.Errorf("type = %v, want remote", server.Meta["type"])
	}
}

// Sync stops for these targets instead of leaving the server out.
var refusesTransport = map[string]bool{"codebuddy": true, "grok": true, "kimi": true, "pi": true}

func TestMCPTransport_UnsupportedOneIsNotedAndNotCounted(t *testing.T) {
	noProjectServer := map[string]bool{"aider": true, "cline": true, "goose": true, "openhands": true}
	for _, target := range Names() {
		if noProjectServer[target] {
			continue
		}
		if sample, _, _, err := emitTransport(t, target, transportServer("http", nil)); err != nil || !writesServer(sample) {
			t.Errorf("%s writes no http server (err %v)", target, err)
		}
		for _, kind := range []string{"sse", "ws", "grpc"} {
			files, omitted, notes, err := emitTransport(t, target, transportServer(kind, nil))
			if (err != nil) != (refusesTransport[target] && !writesServer(files)) {
				t.Errorf("%s: %s: err = %v", target, kind, err)
			}
			if err != nil || writesServer(files) {
				continue
			}
			if !omitted || notes == "" {
				t.Errorf("%s: a %s server left out needs a note (%q) and must not count as written (omitted %v)", target, kind, notes, omitted)
			}
		}
	}
}

func TestMCPTransport_UnsupportedOneIsNotedInUserSync(t *testing.T) {
	for _, target := range []string{"codex", "gemini", "cursor"} {
		notes, buf := adaptertest.NewNotes()
		mcps := []spec.Entry{transportServer("grpc", nil)}
		servers, _ := UserMCPServers(target, mcps, notes)
		tables, _ := UserMCPServerTables(target, mcps, notes)
		notes.FlushCoverageNotes()
		if len(servers)+len(tables) > 0 || !notes.OmittedEntry(target, spec.KindMCP, "server") || buf.String() == "" {
			t.Errorf("%s: wrote %v %v, notes %q", target, servers, tables, buf)
		}
	}
}

// Each of these reads its own block over the portable type.
func TestMCPTransport_NativeTypeDecides(t *testing.T) {
	for _, target := range []string{"copilot", "factory", "kilo"} {
		for _, native := range []string{"http", "streamable-http", "remote", "sse"} {
			if target == "factory" {
				break // leaves out a portable ws server whatever its block says
			}
			server := transportServer("ws", map[string]any{"x-" + target: map[string]any{"type": native}})
			if files, _, notes, err := emitTransport(t, target, server); err != nil || !writesServer(files) {
				t.Errorf("%s: x-%s.type: %s must be written (err %v, notes %q)", target, target, native, err, notes)
			}
		}
		server := transportServer("http", map[string]any{"x-" + target: map[string]any{"type": "grpc"}})
		if files, omitted, notes, err := emitTransport(t, target, server); err != nil || writesServer(files) || !omitted || notes == "" {
			t.Errorf("%s: an unknown native type needs a note (err %v, omitted %v, notes %q):\n%s", target, err, omitted, notes, files)
		}
	}
	local := transportServer("stdio", map[string]any{"x-kilo": map[string]any{"type": "local"}})
	if files, _, _, err := emitTransport(t, "kilo", local); err != nil || !writesServer(files) {
		t.Errorf("kilo: its own name local must be written (err %v):\n%s", err, files)
	}
	ignored := transportServer("grpc", map[string]any{"x-cursor": map[string]any{"type": "http"}})
	if files, omitted, notes, _ := emitTransport(t, "cursor", ignored); writesServer(files) || !omitted || notes == "" {
		t.Errorf("cursor reads no native type, so the server needs a note (omitted %v, notes %q):\n%s", omitted, notes, files)
	}
}

func TestMCPTransport_CommandRunsUnderAnUnknownType(t *testing.T) {
	server := transportServer("stdio", map[string]any{"type": "carrier"})
	for target, written := range map[string]bool{"qoder": true, "trae": true, "warp": true, "windsurf": true, "claude": false, "zed": false} {
		files, omitted, notes, err := emitTransport(t, target, server)
		if err != nil || writesServer(files) != written || omitted == written || (notes == "") != written {
			t.Errorf("%s: written %v, want %v (err %v, omitted %v, notes %q)", target, writesServer(files), written, err, omitted, notes)
		}
	}
}

func TestMCPTransport_UnknownAgentOnlyServerIsLeftOut(t *testing.T) {
	server := transportServer("grpc", map[string]any{"agent-only": true, "env": map[string]any{"A": "b"}})
	agent := spec.Entry{Kind: spec.KindAgent, Name: "reviewer", Path: "agents/reviewer.md", Body: "Review.",
		Meta: map[string]any{"description": "Reviews.", "mcpServers": []any{"server"}}}
	for _, target := range []string{"claude", "kiro", "qoder"} {
		files, notes := emitAgentMCP(t, target, spec.NewBundle([]spec.Entry{server, agent}))
		for path, content := range files {
			if strings.Contains(content, "- server") || strings.Contains(content, "server:\n") {
				t.Errorf("%s: %s names a server no file defines:\n%s", target, path, content)
			}
		}
		if !strings.Contains(notes, "`type`") {
			t.Errorf("%s: notes %q must name the type", target, notes)
		}
	}
}

// Some tools take a disabled server as its off switch alone. The others
// get nothing for it, and the sync has to say so.
func TestMCPTransport_DisabledServerIsWrittenOrNoted(t *testing.T) {
	var offSwitch []string
	for _, target := range Names() {
		if !slices.Contains(registry[target].Capabilities(), spec.KindMCP) {
			continue
		}
		for _, kind := range []string{"ws", "carrier-pigeon"} {
			server := transportServer(kind, map[string]any{"disabled": true})
			server.Name = "paused"
			files, omitted, notes, err := emitTransport(t, target, server)
			written := strings.Contains(files, "paused")
			if err == nil && !written && !omitted && notes == "" {
				t.Errorf("%s: a disabled %s server is counted, not written and not noted:\n%s", target, kind, files)
			}
			if written && kind == "carrier-pigeon" {
				offSwitch = append(offSwitch, target)
			}
		}
	}
	want := []string{"augment", "claude", "codex", "copilot", "factory", "kiro", "opencode"}
	if !slices.Equal(offSwitch, want) {
		t.Errorf("targets that write the off switch = %v, want %v", offSwitch, want)
	}
}

type externalMCPAdapter struct{ Adapter }

func (externalMCPAdapter) Name() string { return "external-tool" }

func TestMCPTransport_ExternalAdapterGetsTheTypeAsWritten(t *testing.T) {
	notes, _ := adaptertest.NewNotes()
	for _, kind := range []string{"remote", "grpc"} {
		got := targetMCPs(externalMCPAdapter{}, []spec.Entry{transportServer(kind, nil)}, notes)
		if len(got) != 1 || got[0].Meta["type"] != kind {
			t.Errorf("type: %s reached the adapter as %v", kind, got)
		}
	}
}
