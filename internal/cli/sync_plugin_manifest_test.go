package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestSyncPluginManifest_UnownedStaysUnclaimed(t *testing.T) {
	for _, target := range []string{"antigravity", "goose"} {
		t.Run(target, func(t *testing.T) {
			testutil.TempCwd(t)
			silence(t)
			output := "    skills-dir: .agents/plugins/team/skills\n"
			if target == "antigravity" {
				output = "    mcp-file: .agents/plugins/team/mcp.json\n"
			}
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\noutputs:\n  "+target+":\n"+output)
			writeFile(t, ".agnostic-ai/skills/probe/SKILL.md", "---\nname: probe\ndescription: Probe.\n---\nProbe.\n")
			writeFile(t, ".agnostic-ai/mcps/probe.yaml", "name: probe\ncommand: probe\n")
			path := filepath.FromSlash(".agents/plugins/team/plugin.json")
			want := "{\n  \"name\": \"custom\", \"version\": \"2.0.0\"\n}\n"
			writeFile(t, path, want)
			for range 2 {
				runSyncOK(t)
				if got := readFile(t, path); got != want {
					t.Errorf("unowned manifest changed: %s", got)
				}
				state := readStateFile(".")
				if slices.Contains(state.Outputs, path) || state.OutputSums[path] != "" {
					t.Errorf("sync claimed unowned manifest: %v", state.Outputs)
				}
			}
			runSyncOK(t, "--check")
		})
	}
}

func TestSyncAntigravity_LegacyPluginManifestSurvivesNextSync(t *testing.T) {
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [antigravity]\noutputs:\n  antigravity:\n    mcp-file: .agents/plugins/team/mcp_config.json\n")
	writeFile(t, ".agnostic-ai/mcps/probe.yaml", "name: probe\ncommand: probe\n")
	path := filepath.FromSlash(".agents/plugins/team/plugin.json")
	for range 2 {
		runSyncOK(t)
		if got := readFile(t, path); !strings.Contains(got, `"name": "team"`) {
			t.Errorf("unexpected manifest: %s", got)
		}
		if !slices.Contains(readStateFile(".").Outputs, path) {
			t.Error("legacy plugin manifest lost sync ownership")
		}
		if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
			t.Errorf("unexpected manifest backup: %v", err)
		}
	}
	runSyncOK(t, "--check")
}

func TestSyncAntigravity_KeepsPreferredPluginManifest(t *testing.T) {
	for _, legacy := range []string{"none", "generated", "hand written"} {
		t.Run(legacy, func(t *testing.T) {
			testutil.TempCwd(t)
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [antigravity]\nbuiltins: []\noutputs:\n  antigravity:\n    skills-dir: .agents/plugins/team/skills\n")
			writeFile(t, ".agnostic-ai/skills/probe/SKILL.md", "---\nname: probe\ndescription: Probe.\n---\nProbe.\n")
			root := ".agents/plugins/team/plugin.json"
			preferred := ".agents/plugins/team/.antigravity-plugin/plugin.json"
			const owned = "{\"name\":\"custom\",\"version\":\"2.0.0\"}\n"
			if legacy == "generated" {
				runSyncOK(t)
			} else if legacy == "hand written" {
				writeFile(t, root, owned)
			}
			writeFile(t, preferred, owned)
			runSyncOK(t)
			if got := readFile(t, preferred); got != owned {
				t.Errorf("preferred manifest changed: %s", got)
			}
			if legacy == "hand written" {
				if got := readFile(t, root); got != owned {
					t.Errorf("unowned duplicate changed: %s", got)
				}
			} else if _, err := os.Stat(root); !os.IsNotExist(err) {
				t.Errorf("generated or nonexistent root manifest should be absent: %v", err)
			}
			runSyncOK(t, "--check")
		})
	}
}
