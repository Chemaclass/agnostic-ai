package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Sync, then import the native file back: the specs must say the same
// references, and a second sync must write the same bytes.
func TestImportMCP_EnvRefsRoundTrip(t *testing.T) {
	for target, tc := range map[string]struct{ native, form string }{
		"claude":   {".mcp.json", `"${GITHUB_TOKEN}"`},
		"codex":    {".codex/config.toml", `env_vars = ["GITHUB_TOKEN"]`},
		"continue": {".continue/mcpServers/gh.yaml", "GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}"},
		"windsurf": {".devin/mcp_config.json", `"${env:GITHUB_TOKEN}"`},
	} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			testutil.Chdir(t, dir)
			silence(t)
			captureLog(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: ["+target+"]\n")
			gh := "name: gh\ncommand: gh-mcp\nenv:\n  GITHUB_TOKEN: ${GITHUB_TOKEN}\n"
			api := "name: api\ntype: http\nurl: https://api.example.com/mcp\nheaders:\n  Authorization: Bearer ${API_KEY}\n  X-Team: ${TEAM_ID}\n"
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "gh.yaml"), gh)
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "api.yaml"), api)

			execCLI(t, "sync", "-t", target)
			first := snapshotEmitted(t, dir)[tc.native]
			if !strings.Contains(first, tc.form) {
				t.Fatalf("%s lacks %s:\n%s", tc.native, tc.form, first)
			}
			if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
				t.Fatal(err)
			}
			execCLI(t, "import", target)

			for file, wants := range map[string][]string{
				"gh.yaml":  {"GITHUB_TOKEN: ${GITHUB_TOKEN}"},
				"api.yaml": {"Authorization: Bearer ${API_KEY}", "X-Team: ${TEAM_ID}"},
			} {
				got := readFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", file))
				for _, want := range wants {
					if !strings.Contains(got, want) {
						t.Errorf("%s lacks %q:\n%s", file, want, got)
					}
				}
			}
			execCLI(t, "sync", "-t", target)
			if second := snapshotEmitted(t, dir)[tc.native]; second != first {
				t.Errorf("%s changed after import:\n%s\nwant:\n%s", tc.native, second, first)
			}
			execCLI(t, "sync", "--check", "-t", target)
		})
	}
}

func TestImportUser_CursorEnvRefsRoundTrip(t *testing.T) {
	home, source := userAgentTestHome(t)
	mcpDir := filepath.Join(source, "mcps")
	writeFile(t, filepath.Join(mcpDir, "gh.yaml"), "name: gh\ncommand: gh-mcp\nenv:\n  GITHUB_TOKEN: ${GITHUB_TOKEN}\n")
	if _, warnings, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("sync: %v\n%s", err, warnings)
	}
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	want := readFile(t, cursorPath)
	if !strings.Contains(want, `"GITHUB_TOKEN":"${env:GITHUB_TOKEN}"`) {
		t.Fatalf("cursor reads ${env:NAME}:\n%s", want)
	}
	if err := os.RemoveAll(mcpDir); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := runImportUserTest(); err != nil {
		t.Fatalf("import: %v\n%s", err, warnings)
	}
	if got := readFile(t, filepath.Join(mcpDir, "gh.yaml")); !strings.Contains(got, "GITHUB_TOKEN: ${GITHUB_TOKEN}") {
		t.Errorf("import must read ${env:NAME} back:\n%s", got)
	}
	if _, warnings, err := runUserAgentTest("--only", "cursor"); err != nil {
		t.Fatalf("sync after import: %v\n%s", err, warnings)
	}
	if got := readFile(t, cursorPath); got != want {
		t.Errorf("mcp.json changed after import:\n%s\nwant:\n%s", got, want)
	}
}
