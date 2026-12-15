package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// Settings and the shared instructions file are imports too, so a
// project that holds only one of them does not get the empty summary.
func TestImport_SummaryCountsSettingsAndInstructions(t *testing.T) {
	cases := []struct {
		name, source, path, content, want string
	}{
		{"claude settings", "claude", ".claude/settings.json", `{"permissions":{"allow":["Bash(ls:*)"]}}` + "\n", "imported 1 settings spec"},
		{"claude instructions", "claude", "CLAUDE.md", "# Project\n\nUse tabs.\n", "imported 1 instructions file"},
		{"codex instructions", "codex", "AGENTS.md", "# Project\n\nUse tabs.\n", "imported 1 instructions file"},
		{"gemini instructions", "gemini", "GEMINI.md", "# Project\n\nUse tabs.\n", "imported 1 instructions file"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.TempCwd(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex, gemini]\n")
			writeFile(t, tc.path, tc.content)

			out, err := importOutput(t, "import", tc.source)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(out, "\n")
			if !slices.Contains(lines, tc.want) || slices.Contains(lines, "nothing to import from "+tc.source) {
				t.Errorf("want the line %q and not the empty summary:\n%s", tc.want, out)
			}
		})
	}
}

// A source with no file at all still gets the empty summary.
func TestImport_SummaryStaysEmptyWhenNothingWasFound(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	out, err := importOutput(t, "import", "zed")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(out, "\n"), "nothing to import from zed") {
		t.Errorf("want the empty summary:\n%s", out)
	}
}

// Every source ends with one summary line, also one whose importer does
// not print it, so a run of several sources never looks complete while
// one says nothing.
func TestImport_EverySourceSaysWhenItHeldNothing(t *testing.T) {
	for _, source := range importer.ImportSourceNames {
		t.Run(source, func(t *testing.T) {
			testutil.TempCwd(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
			out, err := importOutput(t, "import", source)
			if err != nil {
				t.Fatal(err)
			}
			want := "nothing to import from " + source
			switch source {
			case "augment":
				want += " (other Augment configuration is not imported)"
			case "kilo":
				want += " (other Kilo configuration is not imported)"
			}
			if !slices.Contains(strings.Split(out, "\n"), want) {
				t.Errorf("want the line %q:\n%s", want, out)
			}
		})
	}
}

// Grok writes its specs without a summary of its own; the run gives it
// one from what it wrote.
func TestImport_GrokSummaryCountsItsMCPServer(t *testing.T) {
	testutil.TempCwd(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".grok/config.toml", "[mcp_servers.local]\ncommand = \"server\"\n")
	out, err := importOutput(t, "import", "grok", "zed")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	for _, want := range []string{"→ importing from grok", "imported 1 MCP server", "nothing to import from zed"} {
		if !slices.Contains(lines, want) {
			t.Errorf("want the line %q:\n%s", want, out)
		}
	}
}
