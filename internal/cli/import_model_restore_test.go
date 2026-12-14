package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestImportTrae_ReimportKeepsTheModelEntryWhenTheNativeLineIsGone(t *testing.T) {
	effortMapProject(t, "trae", "model:\n  trae: m-one\n  zed: low\n")
	writeFile(t, ".trae/agents/rev.md", strings.Replace(readFile(t, ".trae/agents/rev.md"), "model: m-one\n", "", 1))

	got := reimportModelMap(t, "trae")
	if !hasBlock(got, "model:\n  trae: m-one\n  zed: low\n") {
		t.Errorf("Trae cannot show a shared model, so its entry stays:\n%s", got)
	}
	assertSyncCheckClean(t)
}

func TestImportClaude_ReimportReadsAClaudeAliasEntry(t *testing.T) {
	effortMapProject(t, "claude", "model:\n  claude: opus\n  zed: low\n  default: m-two\n")
	before := readFile(t, ".agnostic-ai/agents/rev.md")
	if got := reimportModelMap(t, "claude"); got != before {
		t.Errorf("an unchanged alias must not rewrite the map:\n%s", got)
	}

	editNativeModel(t, ".claude/agents/rev.md", "model", "sonnet")
	got := reimportModelMap(t, "claude")
	if !strings.Contains(got, "model:\n  claude: sonnet\n  zed: low\n  default: m-two\n") {
		t.Errorf("only claude's entry should change:\n%s", got)
	}
	assertSyncCheckClean(t)
}

func addNativeLine(t *testing.T, file, key, value string) {
	t.Helper()
	content := readFile(t, file)
	if strings.HasSuffix(file, ".toml") {
		writeFile(t, file, fmt.Sprintf("%s = %q\n%s", key, value, content))
		return
	}
	lines := strings.Split(content, "\n")
	lines = append(lines[:1], append([]string{key + ": " + value}, lines[1:]...)...)
	writeFile(t, file, strings.Join(lines, "\n"))
}

func TestImportAgents_ReimportOfARestoredModelDropsTheDeleteMarker(t *testing.T) {
	for _, tc := range modelMapTargets {
		t.Run(tc.target, func(t *testing.T) {
			effortMapProject(t, tc.target, fmt.Sprintf("model:\n  zed: low\n  default: m-two\nx-%s:\n  model: null\n", tc.target))
			addNativeLine(t, tc.file, tc.key, "m-new")

			got := reimportModelMap(t, tc.target)
			want := fmt.Sprintf("model:\n  zed: low\n  default: m-two\n  %s: m-new\n%s", tc.target, peerModelLine(tc.target, "m-new"))
			if !hasBlock(got, want) || strings.Contains(got, "model: null") {
				t.Errorf("the native model joins the map and the marker goes:\n%s", got)
			}
			assertSyncCheckClean(t)
			if native := readFile(t, tc.file); !strings.Contains(native, "m-new") {
				t.Errorf("sync must keep the restored model in %s:\n%s", tc.file, native)
			}
		})
	}
}

func TestImportAgents_ReimportOfARestoredEffortDropsTheDeleteMarker(t *testing.T) {
	for _, tc := range effortMapTargets {
		t.Run(tc.target, func(t *testing.T) {
			effortMapProject(t, tc.target, fmt.Sprintf("effort:\n  zed: low\n  default: high\nx-%s:\n  effort: null\n", tc.target))
			addNativeLine(t, tc.file, tc.key, "medium")

			got := reimportEffortMap(t, tc.target)
			want := fmt.Sprintf("effort:\n  zed: low\n  default: high\n  %s: medium\n", tc.target)
			if !strings.Contains(got, want) || strings.Contains(got, "effort: null") {
				t.Errorf("the native effort joins the map and the marker goes:\n%s", got)
			}
			assertSyncCheckClean(t)
		})
	}
}

func TestImportCodex_ReimportKeepsAVendorAliasEntryAcrossAnUnrelatedEdit(t *testing.T) {
	effortMapProject(t, "codex", "model:\n  claude: opus\n  codex: sol\n")
	native := readFile(t, ".codex/agents/rev.toml")
	if !strings.Contains(native, "gpt-6.2-sol") {
		t.Fatalf("codex should write the alias's id:\n%s", native)
	}
	writeFile(t, ".codex/agents/rev.toml", strings.Replace(native, `description = "r"`, `description = "r2"`, 1))

	got := reimportModelMap(t, "codex")
	if !hasBlock(got, "model:\n  claude: opus\n  codex: sol\n") {
		t.Errorf("the alias must stay so later upgrades apply:\n%s", got)
	}
	assertSyncCheckClean(t)
}

// codexAliasProject syncs a Codex project whose agent and settings
// models come from config and model, then rewrites each native id the
// way the release before the alias moved wrote it. withState false drops
// the sync record, as a fresh clone has none.
func codexAliasProject(t *testing.T, config, model string, withState bool) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n"+config)
	writeFile(t, ".agnostic-ai/agents/rev.md", "---\nname: rev\ndescription: r\n"+model+"---\n\nbody\n")
	writeFile(t, ".agnostic-ai/settings/codex.yaml", model)
	runSyncOK(t)
	agent := readFile(t, ".codex/agents/rev.toml")
	agent = strings.Replace(agent, `description = "r"`, `description = "r2"`, 1)
	writeFile(t, ".codex/agents/rev.toml", strings.ReplaceAll(agent, "gpt-6.2-sol", "gpt-6.1-sol"))
	writeFile(t, ".codex/config.toml", strings.ReplaceAll(readFile(t, ".codex/config.toml"), "gpt-6.2-sol", "gpt-6.1-sol"))
	if !withState {
		if err := os.Remove(".agnostic-ai/.sync-state"); err != nil {
			t.Fatal(err)
		}
	}
}

func assertNoOverlayModel(t *testing.T) {
	t.Helper()
	overlay, err := os.ReadFile(codexOverlayRelPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if strings.Contains(string(overlay), "model") {
		t.Errorf("the overlay must not pin a model the settings alias gives:\n%s", overlay)
	}
}

func TestImportCodex_KeepsAnAliasWhenTheNativeFileHoldsAnEarlierIDOfIt(t *testing.T) {
	shapes := map[string]struct{ config, model, want string }{
		"scalar":      {"", "model: sol\n", "model: sol\n"},
		"target map":  {"", "model:\n  claude: opus\n  codex: sol\n", "model:\n  claude: opus\n  codex: sol\n"},
		"tier":        {"models:\n  fast:\n    codex: sol\n    default: m-two\n", "model: fast\n", "model: fast\n"},
		"tier effort": {"models:\n  fast:\n    codex: sol\n    effort: high\n", "model: fast\n", "model: fast\n"},
		"tier in map": {"models:\n  fast:\n    codex: sol\n", "model:\n  default: fast\n  zed: low\n", "model:\n  default: fast\n  zed: low\n"},
	}
	for name, shape := range shapes {
		for _, withState := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/state=%v", name, withState), func(t *testing.T) {
				codexAliasProject(t, shape.config, shape.model, withState)

				got := reimportModelMap(t, "codex")
				if !hasBlock(got, shape.want) || strings.Contains(got, "gpt-6.1-sol") || strings.Contains(got, "model_reasoning_effort") {
					t.Errorf("the spec must keep the alias:\n%s", got)
				}
				if settings := readFile(t, ".agnostic-ai/settings/codex.yaml"); !strings.Contains(settings, shape.model) {
					t.Errorf("the settings spec must keep the alias:\n%s", settings)
				}
				assertNoOverlayModel(t)
				assertSyncCheckClean(t)
				if native := readFile(t, ".codex/config.toml"); !strings.Contains(native, `model = "gpt-6.2-sol"`) {
					t.Errorf("sync must write the alias's current id:\n%s", native)
				}
			})
		}
	}
}

func TestImportCodex_KeepsAnEarlierAliasIDTheSpecNamesExactly(t *testing.T) {
	codexAliasProject(t, "", "model: gpt-6.1-sol\n", false)

	got := reimportModelMap(t, "codex")
	if !hasBlock(got, "model: gpt-6.1-sol\n") {
		t.Errorf("an id the spec names stays that id:\n%s", got)
	}
	assertSyncCheckClean(t)
}

func TestImportCodex_ReadsAnIDNoAliasHad(t *testing.T) {
	codexAliasProject(t, "", "model: sol\n", false)
	writeFile(t, ".codex/agents/rev.toml", strings.Replace(readFile(t, ".codex/agents/rev.toml"), "gpt-6.1-sol", "gpt-9-nova", 1))
	writeFile(t, ".codex/config.toml", strings.Replace(readFile(t, ".codex/config.toml"), "gpt-6.1-sol", "gpt-9-nova", 1))

	got := reimportModelMap(t, "codex")
	if !hasBlock(got, "model: gpt-9-nova\n") {
		t.Errorf("a model no alias had replaces the alias:\n%s", got)
	}
	if overlay := readFile(t, codexOverlayRelPath()); !strings.Contains(overlay, `model = "gpt-9-nova"`) {
		t.Errorf("the overlay keeps a model no alias had:\n%s", overlay)
	}
}
