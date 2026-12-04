package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImportCrush_RoundTripFixedPoint emits a kit-sink bundle to crush,
// wipes the source specs, imports the emitted tree back, then re-emits.
// The second emit must byte-match the first: import reconstructs rules
// (from the inlined `## Rules` block in AGENTS.md), skills (from
// `.agents/skills/`), the PreToolUse hook (from `crush.json`), and MCP
// servers (from `crush.json`).
func TestImportCrush_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [crush]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"),
		"---\nname: r1\n---\n\nrule one body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r2.md"),
		"---\nname: r2\n---\n\nrule two body\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"),
		"---\nname: my-skill\ndescription: An example skill\n---\n\nSkill body here.\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "no-rm-rf.yaml"),
		"name: no-rm-rf\nevent: PreToolUse\nmatcher: \"^bash$\"\ncommand: \"./hooks/no-rm-rf.sh\"\ntimeout: 10\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"),
		"name: guard\nevent: PreToolUse\ncommand: .crush/hooks/guard\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "shared.yaml"),
		"name: shared\nevent: PreToolUse\ncommand: .agnostic-ai/scripts/shared.sh\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "scripts", "shared.sh"), "exit 2\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "unicode.yaml"),
		"name: unicode\nevent: PreToolUse\ncommand: ./.crush/hooks/prüfen.sh\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "operator.yaml"),
		"name: operator\nevent: PreToolUse\ncommand: ./.crush/hooks/guard.sh&&true\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "stdio-server.yaml"),
		"name: stdio-server\ncommand: npx\nargs:\n  - -y\n  - \"@modelcontextprotocol/server-filesystem\"\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "http-server.yaml"),
		"name: http-server\ntype: http\nurl: https://example.test/mcp\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "sse-server.yaml"),
		"name: sse-server\ntype: sse\nurl: https://example.test/sse\n")

	execCLI(t, "sync", "-t", "crush")
	first := snapshotEmitted(t, dir)
	if _, ok := first["crush.json"]; !ok {
		t.Fatalf("first emit produced no crush.json: %v", keys(first))
	}
	if _, ok := first[".agents/skills/my-skill/SKILL.md"]; !ok {
		t.Fatalf("first emit produced no skill folder: %v", keys(first))
	}
	if !strings.Contains(first["crush.json"], `"PreToolUse"`) {
		t.Fatalf("first emit produced no hooks.PreToolUse: %s", first["crush.json"])
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "crush")

	// Rules come from the inlined `## Rules` block in AGENTS.md.
	r1 := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"))
	if !strings.Contains(r1, "name: r1") || !strings.Contains(r1, "rule one body") {
		t.Errorf("rule r1 not reconstructed from AGENTS.md:\n%s", r1)
	}
	r2 := readFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r2.md"))
	if !strings.Contains(r2, "rule two body") {
		t.Errorf("rule r2 not reconstructed:\n%s", r2)
	}
	// Skill folder round-trips (with its description).
	skill := readFile(t, filepath.Join(dir, ".agnostic-ai", "skills", "my-skill", "SKILL.md"))
	if !strings.Contains(skill, "description: An example skill") || !strings.Contains(skill, "Skill body here.") {
		t.Errorf("skill not reconstructed:\n%s", skill)
	}
	// Hook: crush's own `name` field becomes both the spec filename and
	// its `name:` key, so a named hook re-imports at the same path.
	// `^bash$` is Crush's shell matcher, so the hook imports portable.
	hook := readFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "no-rm-rf.yaml"))
	for _, want := range []string{"name: no-rm-rf", "on: before-tool", "match: shell", "command: ./hooks/no-rm-rf.sh", "timeout: 10"} {
		if !strings.Contains(hook, want) {
			t.Errorf("hook not reconstructed, missing %q:\n%s", want, hook)
		}
	}
	// Only the copied script gains ./; import keeps every command as
	// written, since it does not copy .crush/hooks/ scripts back.
	for name, want := range map[string]string{
		"guard":    "command: .crush/hooks/guard\n",
		"shared":   "command: ./.crush/hooks/shared.sh\n",
		"unicode":  "command: ./.crush/hooks/prüfen.sh\n",
		"operator": "command: ./.crush/hooks/guard.sh&&true\n",
	} {
		if got := readFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", name+".yaml")); !strings.Contains(got, want) {
			t.Errorf("%s: want %q in:\n%s", name, want, got)
		}
	}
	// MCP: crush.json carries an explicit `type` on all three transports.
	stdio := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "stdio-server.yaml"))
	if !strings.Contains(stdio, "type: stdio") || !strings.Contains(stdio, "command: npx") {
		t.Errorf("stdio mcp not reconstructed:\n%s", stdio)
	}
	httpMCP := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "http-server.yaml"))
	if !strings.Contains(httpMCP, "type: http") || !strings.Contains(httpMCP, "url: https://example.test/mcp") {
		t.Errorf("http mcp not reconstructed:\n%s", httpMCP)
	}
	// sse must round-trip as its own type, not collapse into http: crush
	// routes the two to different transports (see #586).
	sseMCP := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "sse-server.yaml"))
	if !strings.Contains(sseMCP, "type: sse") || !strings.Contains(sseMCP, "url: https://example.test/sse") {
		t.Errorf("sse mcp not reconstructed:\n%s", sseMCP)
	}

	execCLI(t, "sync", "-t", "crush")
	second := snapshotEmitted(t, dir)
	assertEmittedEqual(t, first, second)
}

// TestImportCrush_UnknownStaysRejected guards the wiring: crush is a
// known source, but a typo near it still fails fast in a multi-source
// import.
func TestImportCrush_KnownSourceWiredIn(t *testing.T) {
	if !isKnownImportSource("crush") {
		t.Error("crush should be a known import source")
	}
	if !isKnownImportSource("kiro") {
		t.Error("kiro should be a known import source")
	}
	sources := importSources()
	for _, want := range []string{"crush", "kiro"} {
		if !strings.Contains(sources, want) {
			t.Errorf("importSources() missing %q: %s", want, sources)
		}
	}
}

// TestImportCrush_HookNameCannotEscapeHooksDir regresses #831. A Crush
// hook name is a free-form TUI label: `../escape` must not steer the
// written spec out of the hooks directory, and the label must survive in
// the spec's `name:` field either way.
func TestImportCrush_HookNameCannotEscapeHooksDir(t *testing.T) {
	for _, name := range []string{"../escape", "nested/deep", "..", ".", "nul\x00byte"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)

			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [crush]\n")
			quoted, err := json.Marshal(name)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"PreToolUse":[{"name":`+
				string(quoted)+`,"matcher":"^bash$","command":"echo unsafe"}]}}`)

			execCLI(t, "import", "crush")

			hooksDir := filepath.Join(dir, ".agnostic-ai", "hooks")
			written := []string{}
			if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || filepath.Ext(path) != ".yaml" || d.Name() == "agnostic-ai.yaml" {
					return err
				}
				written = append(written, path)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if len(written) != 1 {
				t.Fatalf("expected exactly one hook spec, got %v", written)
			}
			if filepath.Dir(written[0]) != hooksDir {
				t.Fatalf("hook spec escaped %s: %s", hooksDir, written[0])
			}
			var got struct {
				Name    string `yaml:"name"`
				Command string `yaml:"command"`
			}
			body := readFile(t, written[0])
			if err := yaml.Unmarshal([]byte(body), &got); err != nil {
				t.Fatalf("spec is not valid yaml:\n%s\n%v", body, err)
			}
			if got.Name != name {
				t.Errorf("friendly name not preserved: got %q, want %q", got.Name, name)
			}
			if got.Command != "echo unsafe" {
				t.Errorf("command not preserved: got %q", got.Command)
			}
		})
	}
}

// Sync writes a copied hook script as ./.crush/hooks/<name> so Crush runs
// it as a script (#1695). Import does not copy that script back, so it
// keeps the ./ and the command still runs after a round trip; the older
// form without ./ also reads back as written.
func TestImportCrushHooks_KeepsScriptPathsAsWritten(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "crush.json"), `{"hooks":{"PreToolUse":[`+
		`{"name":"synced","command":"export AGNOSTIC_AI_TARGET=crush; ./.crush/hooks/guard.sh --fast"},`+
		`{"name":"older","command":"export AGNOSTIC_AI_TARGET=crush; .crush/hooks/guard.sh"},`+
		`{"name":"own","command":"./x.sh"},`+
		`{"name":"unicode","command":"./.crush/hooks/prüfen.sh"},`+
		`{"name":"operator","command":"./.crush/hooks/guard.sh&&true"}]}}`)
	hooksDir := filepath.Join(dir, ".agnostic-ai", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := importCrushHooks(dir, hooksDir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"synced":   "command: ./.crush/hooks/guard.sh --fast",
		"older":    "command: .crush/hooks/guard.sh",
		"own":      "command: ./x.sh",
		"unicode":  "command: ./.crush/hooks/prüfen.sh",
		"operator": "command: ./.crush/hooks/guard.sh&&true",
	} {
		if got := readFile(t, filepath.Join(hooksDir, name+".yaml")); !strings.Contains(got, want+"\n") {
			t.Errorf("%s: want %q in:\n%s", name, want, got)
		}
	}
}
