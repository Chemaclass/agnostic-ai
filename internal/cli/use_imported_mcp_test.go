package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An edit saved after use compared the file and before the sync wrote
// it is kept as a backup and reported (#4188).
func TestUse_KeepsAnEditSavedBetweenTheComparisonAndTheWrite(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	writeFile(t, ".mcp.json", oneLineMCPFile)
	edited := `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server"]},"late":{"command":"late-server"}}}` + "\n"
	afterImportedMCPComparison = func(path string) {
		if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
			t.Errorf("edit %s: %v", path, err)
		}
	}
	t.Cleanup(func() { afterImportedMCPComparison = nil })
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the edit it wrote over:\n%s", all)
	}
	if data, err := os.ReadFile(".mcp.json.bak"); err != nil || string(data) != edited {
		t.Errorf(".mcp.json.bak = %q (%v), want the late edit", data, err)
	}
}

// mcpRenderOf returns what target renders for the MCP file at path.
func mcpRenderOf(t *testing.T, renders *targetRenders, cfg *config.Config, target, path string) string {
	t.Helper()
	adapter, err := adapters.Resolve(target)
	if err != nil {
		t.Fatalf("resolve %s: %v", target, err)
	}
	for _, f := range renders.capture(adapter, cfg).files {
		if f.Path == path {
			return f.Content
		}
	}
	t.Fatalf("%s does not write %s", target, path)
	return ""
}

// Two targets write .mcp.json and the last one wins. A file that equals
// only the losing render is not what the sync writes, so it keeps its
// backup (#4188).
func TestImportedMCPBaselines_KeepsTheBackupWhenOnlyTheLosingRenderMatches(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codebuddy]\nsync:\n  collision-policy: prefer-spec\noutputs:\n  codebuddy:\n    root-mcp-file: .mcp.json\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".agnostic-ai/mcps/fs.yaml", "name: fs\ncommand: npx\nargs: [-y, fs-server]\n")
	cfg, b, err := loadProject(".")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	renders := newTargetRenders(cfg, b, adapters.DiscardNotes)
	loser := mcpRenderOf(t, renders, cfg, "claude", ".mcp.json")
	if winner := mcpRenderOf(t, renders, cfg, "codebuddy", ".mcp.json"); winner == loser {
		t.Fatalf("both targets render the same file, so the test proves nothing:\n%s", winner)
	}
	writeFile(t, ".mcp.json", loser)
	files := unledgeredMCPFiles(renders, cfg, cfg.Targets, nil)
	if len(files) != 1 || files[0].target != "claude" {
		t.Fatalf("unledgered files = %+v, want .mcp.json from claude", files)
	}

	got := importedMCPBaselines(files, renders, cfg, cfg.Targets, []string{"claude"})

	if len(got) != 0 {
		t.Errorf("baselines = %v, want none for a path two targets write differently", got)
	}
}

// A file with two definitions under one server name loses the first one
// when it is written again, so it keeps its backup (#4188).
func TestUse_KeepsABackupOfAnMCPFileWithADuplicateServerName(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
	original := `{"mcpServers":{"fs":{"command":"first-server"},"fs":{"command":"npx","args":["-y","fs-server"]}}}` + "\n"
	writeFile(t, ".mcp.json", original)
	log := captureLog(t)

	out, err := runCLI(t, "use", "codex")
	if err != nil {
		t.Fatalf("use codex: %v\n%s", err, out)
	}

	if all := out + log.String(); !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
		t.Errorf("use did not report the file it wrote over:\n%s", all)
	}
	if data, err := os.ReadFile(".mcp.json.bak"); err != nil || string(data) != original {
		t.Errorf(".mcp.json.bak = %q (%v), want both definitions", data, err)
	}
}

func TestSameJSONDocument(t *testing.T) {
	for name, tc := range map[string]struct {
		a, b string
		want bool
	}{
		"spacing and key order":   {`{"a":1,"b":[1,2]}`, "{\n \"b\": [1, 2],\n \"a\": 1\n}\n", true},
		"another value":           {`{"a":1}`, `{"a":2}`, false},
		"array order":             {`{"a":[1,2]}`, `{"a":[2,1]}`, false},
		"number spelling":         {`{"a":1}`, `{"a":1.0}`, false},
		"duplicate key":           {`{"a":1,"a":2}`, `{"a":2}`, false},
		"nested duplicate key":    {`{"s":{"x":{"c":"one","c":"two"}}}`, `{"s":{"x":{"c":"two"}}}`, false},
		"duplicate in an array":   {`[{"a":1,"a":1}]`, `[{"a":1}]`, false},
		"same key in two objects": {`[{"a":1},{"a":1}]`, `[{"a":1},{"a":1}]`, true},
		"comment":                 {"// note\n{\"a\":1}", `{"a":1}`, false},
		"trailing value":          {`{"a":1} {"b":2}`, `{"a":1}`, false},
		"cut short":               {`{"a":1`, `{"a":1}`, false},
		"unpaired surrogate":      {`{"a":"x` + "\\" + `ud800"}`, `{"a":"x` + "\U0000FFFD" + `"}`, false},
		"surrogate pair":          {`{"a":"` + "\\" + `ud83d` + "\\" + `ude00"}`, `{"a":"` + "\U0001F600" + `"}`, false},
		"invalid UTF-8":           {"{\"a\":\"x\xff\"}", `{"a":"x` + "\U0000FFFD" + `"}`, false},
	} {
		if got := sameJSONDocument([]byte(tc.a), []byte(tc.b)); got != tc.want {
			t.Errorf("%s: sameJSONDocument = %v, want %v", name, got, tc.want)
		}
	}
}

// Antigravity's MCP file has its own path lookup. use imports it and
// writes it again with the same servers, so it is no hand edit (#4188).
func TestUse_DoesNotCallAnImportedAntigravityMCPFileAHandEdit(t *testing.T) {
	for name, tc := range map[string]struct{ config, path string }{
		"default path": {"version: 1\ntargets: [codex]\n", ".agents/mcp_config.json"},
		"mcp-file override": {
			"version: 1\ntargets: [codex]\noutputs:\n  antigravity:\n    mcp-file: tools/servers.json\n",
			"tools/servers.json",
		},
		// Claude reads .mcp.json too, but it is no target here.
		"mcp-file override at Claude's path": {
			"version: 1\ntargets: [codex]\noutputs:\n  antigravity:\n    mcp-file: .mcp.json\n",
			".mcp.json",
		},
	} {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			writeFile(t, "agnostic-ai.yaml", tc.config)
			writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
			runSyncOK(t)
			// A rules folder is the marker that makes use import the tool.
			writeFile(t, ".agents/rules/style.md", "Use tabs.\n")
			writeFile(t, tc.path, oneLineMCPFile)
			log := captureLog(t)

			out, err := runCLI(t, "use", "antigravity")
			if err != nil {
				t.Fatalf("use antigravity: %v\n%s", err, out)
			}

			all := out + log.String()
			if !strings.Contains(all, "1 MCP server") {
				t.Fatalf("use did not import the MCP file, so the test proves nothing:\n%s", all)
			}
			if strings.Contains(all, "overwrote a hand edit") {
				t.Errorf("use reported its own import as a hand edit:\n%s", all)
			}
			if _, err := os.Stat(tc.path + ".bak"); err == nil {
				t.Errorf("use kept %s.bak of a file whose servers it imported", tc.path)
			}
			if got := readFile(t, tc.path); !strings.Contains(got, "fs-server") {
				t.Errorf("%s lost the server:\n%s", tc.path, got)
			}
		})
	}
}

// Decoding turns text that is not valid Unicode into U+FFFD, so such a
// file would compare equal to the new one and lose its only copy. It
// keeps its backup (#4188).
func TestUse_KeepsABackupOfAnMCPFileWithTextThatIsNotUnicode(t *testing.T) {
	for name, value := range map[string]string{
		"unpaired surrogate escape": "tok" + "\\" + "ud800",
		"invalid UTF-8":             "tok\xff",
	} {
		t.Run(name, func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			writeFile(t, "CLAUDE.md", "# My project\n\nUse pnpm.\n")
			original := `{"mcpServers":{"fs":{"command":"npx","args":["-y","fs-server","` + value + `"]}}}` + "\n"
			writeFile(t, ".mcp.json", original)
			log := captureLog(t)

			out, err := runCLI(t, "use", "codex")
			if err != nil {
				t.Fatalf("use codex: %v\n%s", err, out)
			}

			if all := out + log.String(); !strings.Contains(all, "overwrote a hand edit to .mcp.json") {
				t.Errorf("use did not report the file it wrote over:\n%s", all)
			}
			if data, err := os.ReadFile(".mcp.json.bak"); err != nil || string(data) != original {
				t.Errorf(".mcp.json.bak = %q (%v), want the original bytes", data, err)
			}
		})
	}
}
