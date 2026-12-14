package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// syncRecord says what the sync record holds for the moved `sol` alias
// when import runs.
type syncRecord int

const (
	// recordsEarlierID is a record the release before the move wrote.
	recordsEarlierID syncRecord = iota
	// noRecord is a fresh clone, which has no sync record.
	noRecord
	// recordsCurrentID is a sync after the move, so a native file with
	// the earlier id was edited by hand.
	recordsCurrentID
)

// codexAliasProject syncs a Codex project whose agent and settings
// models come from config and model, then rewrites each native id the
// way the release before the alias moved wrote it.
func codexAliasProject(t *testing.T, config, model string, record syncRecord) {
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
	switch record {
	case recordsEarlierID:
		seedModelAlias(t, ".", "codex", "sol", "gpt-6.1-sol")
	case noRecord:
		if err := os.Remove(".agnostic-ai/.sync-state"); err != nil {
			t.Fatal(err)
		}
	}
}

func assertNoOverlayModel(t *testing.T) {
	t.Helper()
	overlay, err := os.ReadFile(".agnostic-ai/overlays/codex.config.toml")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if strings.Contains(string(overlay), "model") {
		t.Errorf("the overlay must not pin a model the settings alias gives:\n%s", overlay)
	}
}

var codexAliasShapes = map[string]struct{ config, model, want string }{
	"scalar":      {"", "model: sol\n", "model: sol\n"},
	"target map":  {"", "model:\n  claude: opus\n  codex: sol\n", "model:\n  claude: opus\n  codex: sol\n"},
	"tier":        {"models:\n  fast:\n    codex: sol\n    default: m-two\n", "model: fast\n", "model: fast\n"},
	"tier effort": {"models:\n  fast:\n    codex: sol\n    effort: high\n", "model: fast\n", "model: fast\n"},
	"tier in map": {"models:\n  fast:\n    codex: sol\n", "model:\n  default: fast\n  zed: low\n", "model:\n  default: fast\n  zed: low\n"},
}

func TestImportCodex_KeepsAnAliasWhenTheNativeFileHoldsAnEarlierIDOfIt(t *testing.T) {
	for name, shape := range codexAliasShapes {
		for record, label := range map[syncRecord]string{recordsEarlierID: "earlier record", noRecord: "no record"} {
			t.Run(name+"/"+label, func(t *testing.T) {
				codexAliasProject(t, shape.config, shape.model, record)

				got := reimportModelMap(t, "codex")
				if !hasBlock(got, shape.want) || strings.Contains(got, "gpt-6.1-sol") || strings.Contains(got, "model_reasoning_effort") {
					t.Errorf("the spec must keep the alias:\n%s", got)
				}
				if settings := readFile(t, ".agnostic-ai/settings/codex.yaml"); !strings.HasPrefix(settings, shape.model) {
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

func TestImportCodex_ReadsAnEarlierAliasIDTheRecordContradictsAsAnExactID(t *testing.T) {
	for _, name := range []string{"scalar", "target map", "tier"} {
		shape := codexAliasShapes[name]
		t.Run(name, func(t *testing.T) {
			codexAliasProject(t, shape.config, shape.model, recordsCurrentID)

			got := reimportModelMap(t, "codex")
			if !strings.Contains(got, "gpt-6.1-sol") {
				t.Errorf("a hand edit after a sync of the current id is an exact id:\n%s", got)
			}
			if overlay := readFile(t, ".agnostic-ai/overlays/codex.config.toml"); !strings.Contains(overlay, `model = "gpt-6.1-sol"`) {
				t.Errorf("the overlay keeps the edited model:\n%s", overlay)
			}
			assertSyncCheckClean(t)
			if native := readFile(t, ".codex/agents/rev.toml"); !strings.Contains(native, `model = "gpt-6.1-sol"`) {
				t.Errorf("sync must keep the edit:\n%s", native)
			}
		})
	}
}

func TestImportCodex_KeepsAnEarlierAliasIDTheSpecNamesExactly(t *testing.T) {
	codexAliasProject(t, "", "model: gpt-6.1-sol\n", noRecord)

	got := reimportModelMap(t, "codex")
	if !hasBlock(got, "model: gpt-6.1-sol\n") {
		t.Errorf("an id the spec names stays that id:\n%s", got)
	}
	assertSyncCheckClean(t)
}

func TestImportCodex_ReadsAnIDNoAliasHad(t *testing.T) {
	codexAliasProject(t, "", "model: sol\n", noRecord)
	writeFile(t, ".codex/agents/rev.toml", strings.Replace(readFile(t, ".codex/agents/rev.toml"), "gpt-6.1-sol", "gpt-9-nova", 1))
	writeFile(t, ".codex/config.toml", strings.Replace(readFile(t, ".codex/config.toml"), "gpt-6.1-sol", "gpt-9-nova", 1))

	got := reimportModelMap(t, "codex")
	if !hasBlock(got, "model: gpt-9-nova\n") {
		t.Errorf("a model no alias had replaces the alias:\n%s", got)
	}
	if overlay := readFile(t, ".agnostic-ai/overlays/codex.config.toml"); !strings.Contains(overlay, `model = "gpt-9-nova"`) {
		t.Errorf("the overlay keeps a model no alias had:\n%s", overlay)
	}
}

func TestImportCodex_WritesNoOverlayModelTheSettingsAliasGives(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/settings/codex.yaml", "model: sol\n")
	runSyncOK(t)

	if out, err := runCLI(t, "import", "codex"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	assertNoOverlayModel(t)
}

func TestImportCodex_KeepsTheSettingsAliasWhenItPromotesTheEffort(t *testing.T) {
	codexAliasProject(t, "", "model: sol\neffort: high\n", noRecord)

	reimportModelMap(t, "codex")
	if settings := readFile(t, ".agnostic-ai/settings/codex.yaml"); settings != "model: sol\neffort: high\n" {
		t.Errorf("the settings spec must keep its alias:\n%s", settings)
	}
	assertNoOverlayModel(t)
}

func TestImportCodex_KeepsTheSettingsModelLineAsWrittenWhenItPromotesTheEffort(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	settings := "model: {codex: sol, claude: opus} # map\npermissions:\n  allow: [\"Bash(ls:*)\"]\n"
	writeFile(t, ".agnostic-ai/settings/codex.yaml", settings)
	runSyncOK(t)
	if err := os.Remove(".agnostic-ai/.sync-state"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".codex/config.toml", readFile(t, ".codex/config.toml")+"model_reasoning_effort = \"high\"\n")

	if out, err := runCLI(t, "import", "codex", "--overwrite"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readFile(t, ".agnostic-ai/settings/codex.yaml"); got != settings+"effort: high\n" {
		t.Errorf("the model line must stay as written, with the effort after it:\n%s", got)
	}
	assertNoOverlayModel(t)
}

const overlayPinNote = "delete that line so sync follows sol"

// codexOverlayProject syncs a Codex project whose settings give `sol`
// and whose overlay holds overlay.
func codexOverlayProject(t *testing.T, overlay string, record syncRecord) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	writeFile(t, ".agnostic-ai/settings/codex.yaml", "model: sol\n")
	writeFile(t, ".agnostic-ai/overlays/codex.config.toml", overlay)
	runSyncOK(t)
	if record == noRecord {
		if err := os.Remove(".agnostic-ai/.sync-state"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportCodex_KeepsAModelTheOverlayHolds(t *testing.T) {
	for name, tc := range map[string]struct {
		overlay string
		record  syncRecord
		args    []string
		note    bool
	}{
		"current id, no record":  {"model = \"gpt-6.2-sol\"\n", noRecord, nil, true},
		"earlier id, record":     {"model = \"gpt-6.1-sol\"\n", recordsCurrentID, nil, true},
		"pin with a comment":     {"# pinned for the eval\nmodel = \"gpt-6.1-sol\"\n", noRecord, []string{"--overwrite"}, true},
		"model no alias had":     {"model = \"gpt-9-nova\"\n", noRecord, nil, false},
		"pin beside another key": {"model = \"gpt-6.2-sol\"\napproval_policy = \"never\"\n", recordsCurrentID, []string{"--overwrite"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			codexOverlayProject(t, tc.overlay, tc.record)

			out, err := runCLI(t, append([]string{"import", "codex"}, tc.args...)...)
			if err != nil {
				t.Fatalf("import: %v\n%s", err, out)
			}
			if got := readFile(t, ".agnostic-ai/overlays/codex.config.toml"); got != tc.overlay {
				t.Errorf("the overlay must stay as written:\n%s", got)
			}
			if strings.Contains(out, overlayPinNote) != tc.note {
				t.Errorf("note printed = %v, want %v:\n%s", !tc.note, tc.note, out)
			}
		})
	}
}

func TestImportCodex_WritesTheNativeIDIntoAnOverlayModelAndNotesIt(t *testing.T) {
	codexOverlayProject(t, "model = \"gpt-6.1-sol\"\n", noRecord)
	writeFile(t, ".codex/config.toml", strings.Replace(readFile(t, ".codex/config.toml"), "gpt-6.1-sol", "gpt-6.2-sol", 1))

	out, err := runCLI(t, "import", "codex", "--overwrite")
	if err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readFile(t, ".agnostic-ai/overlays/codex.config.toml"); got != "model = \"gpt-6.2-sol\"\n" {
		t.Errorf("the overlay line takes the native id:\n%s", got)
	}
	if !strings.Contains(out, `pins model = "gpt-6.2-sol"`) || strings.Contains(out, "gpt-6.1-sol") {
		t.Errorf("the note must name the id the overlay holds now:\n%s", out)
	}
}

// codexTierEffortProject syncs a Codex project whose tier `fast` sets
// effort high and whose settings give model, then sets the sync record
// to record: "record", "none" or "corrupt".
func codexTierEffortProject(t *testing.T, tier, file, model, record string) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: []\nmodels:\n  fast: "+tier+"\n")
	writeFile(t, ".agnostic-ai/settings/"+file, model)
	runSyncOK(t)
	switch record {
	case "none":
		if err := os.Remove(".agnostic-ai/.sync-state"); err != nil {
			t.Fatal(err)
		}
	case "corrupt":
		writeFile(t, ".agnostic-ai/.sync-state", "{not json")
	}
}

// settingsEffortLines lists each settings spec line that sets an effort.
func settingsEffortLines(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".agnostic-ai/settings")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, entry := range entries {
		for _, line := range strings.Split(readFile(t, ".agnostic-ai/settings/"+entry.Name()), "\n") {
			if strings.Contains(line, "effort") {
				lines = append(lines, entry.Name()+": "+line)
			}
		}
	}
	return lines
}

func readOptionalFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func TestImportCodex_LeavesOutAnEffortTheModelTierGives(t *testing.T) {
	shapes := map[string]struct{ tier, file, model string }{
		"tier in base":          {"{codex: sol, effort: high}", "base.yaml", "model: fast\n"},
		"tier in codex.yaml":    {"{codex: sol, effort: high}", "codex.yaml", "model: fast\n"},
		"tier as map default":   {"{codex: sol, effort: high}", "base.yaml", "model: {default: fast}\n"},
		"tier exact id":         {"{codex: gpt-9-nova, effort: high}", "base.yaml", "model: fast\n"},
		"effort for codex only": {"{codex: sol, effort: {codex: high}}", "base.yaml", "model: fast\n"},
	}
	for name, shape := range shapes {
		for _, record := range []string{"record", "none", "corrupt"} {
			for _, args := range [][]string{nil, {"--overwrite"}} {
				t.Run(fmt.Sprintf("%s/%s/%v", name, record, args), func(t *testing.T) {
					codexTierEffortProject(t, shape.tier, shape.file, shape.model, record)
					if native := readFile(t, ".codex/config.toml"); !strings.Contains(native, `model_reasoning_effort = "high"`) {
						t.Fatalf("sync must write the tier's effort:\n%s", native)
					}

					out, err := runCLI(t, append([]string{"import", "codex"}, args...)...)
					if err != nil {
						t.Fatalf("import: %v\n%s", err, out)
					}
					if lines := settingsEffortLines(t); len(lines) > 0 {
						t.Errorf("no settings spec may gain an effort the tier gives: %q\n%s", lines, out)
					}
					overlay := readOptionalFile(t, ".agnostic-ai/overlays/codex.config.toml")
					if strings.Contains(overlay, "model_reasoning_effort") {
						t.Errorf("the overlay must not pin the tier's effort:\n%s", overlay)
					}
					settings := readFile(t, ".agnostic-ai/settings/"+shape.file)
					if out, err := runCLI(t, "import", "codex"); err != nil {
						t.Fatalf("second import: %v\n%s", err, out)
					}
					if again := readFile(t, ".agnostic-ai/settings/"+shape.file); again != settings || readOptionalFile(t, ".agnostic-ai/overlays/codex.config.toml") != overlay {
						t.Errorf("a second import must change nothing:\n%s", again)
					}

					writeFile(t, "agnostic-ai.yaml", strings.Replace(readFile(t, "agnostic-ai.yaml"), "high", "low", 1))
					assertSyncCheckClean(t)
					if native := readFile(t, ".codex/config.toml"); !strings.Contains(native, `model_reasoning_effort = "low"`) {
						t.Errorf("sync must follow the tier's new effort:\n%s", native)
					}
				})
			}
		}
	}
}

func TestImportCodex_ImportsAnEffortThatDiffersFromTheTier(t *testing.T) {
	shapes := map[string]string{
		"edited by hand":         "{codex: sol, effort: high}",
		"effort for another one": "{codex: sol, effort: {claude: high}}",
	}
	for name, tier := range shapes {
		for _, record := range []string{"record", "none"} {
			t.Run(name+"/"+record, func(t *testing.T) {
				codexTierEffortProject(t, tier, "base.yaml", "model: fast\n", record)
				native := readFile(t, ".codex/config.toml")
				if strings.Contains(native, "model_reasoning_effort") {
					native = strings.Replace(native, `model_reasoning_effort = "high"`, `model_reasoning_effort = "low"`, 1)
				} else {
					native += "model_reasoning_effort = \"low\"\n"
				}
				writeFile(t, ".codex/config.toml", native)

				if out, err := runCLI(t, "import", "codex"); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}
				if got := readFile(t, ".agnostic-ai/settings/codex.yaml"); got != "effort: low\n" {
					t.Errorf("an effort the tier does not give is imported:\n%s", got)
				}
				assertSyncCheckClean(t)
				if native := readFile(t, ".codex/config.toml"); !strings.Contains(native, `model_reasoning_effort = "low"`) {
					t.Errorf("sync must keep the edit:\n%s", native)
				}
			})
		}
	}
}

func TestImportCodex_KeepsAnEffortAnEarlierImportWroteAndNotesIt(t *testing.T) {
	for _, record := range []string{"record", "none"} {
		t.Run(record, func(t *testing.T) {
			codexTierEffortProject(t, "{codex: sol, effort: high}", "base.yaml", "model: fast\n", record)
			settings := "# seeded by import\neffort: high # pinned\nx-codex: {approval_policy: never}\n"
			writeFile(t, ".agnostic-ai/settings/codex.yaml", settings)

			out, err := runCLI(t, "import", "codex", "--overwrite")
			if err != nil {
				t.Fatalf("import: %v\n%s", err, out)
			}
			if got := readFile(t, ".agnostic-ai/settings/codex.yaml"); got != settings {
				t.Errorf("the settings spec must stay as written:\n%s", got)
			}
			if !strings.Contains(out, filepath.FromSlash(".agnostic-ai/settings/codex.yaml")+" sets effort: high, the effort of model tier fast; delete that line so sync follows fast") {
				t.Errorf("the note must name the file and the effort it holds:\n%s", out)
			}
			if overlay := readOptionalFile(t, ".agnostic-ai/overlays/codex.config.toml"); strings.Contains(overlay, "model_reasoning_effort") {
				t.Errorf("the overlay must not pin the effort:\n%s", overlay)
			}
		})
	}
}

// settingsEffortTargets names each target's settings spec, native file
// and native effort key, and the overlay an import may fill.
var settingsEffortTargets = map[string]struct{ spec, native, key, overlay string }{
	"claude":    {"claude.yaml", ".claude/settings.json", "effortLevel", ".agnostic-ai/overlays/claude.settings.json"},
	"qwen":      {"qwen.yaml", ".qwen/settings.json", "reasoningEffort", ""},
	"codebuddy": {"codebuddy.yaml", ".codebuddy/settings.json", "reasoningEffort", ""},
	"pi":        {"pi.yaml", ".pi/settings.json", "defaultThinkingLevel", ""},
	"factory":   {"factory.yaml", ".factory/settings.json", "reasoningEffort", ""},
	"augment":   {"permissions-augment.yaml", ".augment/settings.json", "defaultThinkingLevel", ""},
	"copilot":   {"copilot.yaml", ".github/copilot/settings.json", "effortLevel", ""},
	"junie":     {"junie.yaml", ".junie/config.json", "effort", ""},
}

func TestImport_LeavesOutASettingsEffortTheModelTierGives(t *testing.T) {
	for target, files := range settingsEffortTargets {
		for _, record := range []string{"record", "none"} {
			t.Run(target+"/"+record, func(t *testing.T) {
				testutil.Chdir(t, t.TempDir())
				silence(t)
				writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+target+"]\nbuiltins: []\nmodels:\n  fast: {default: m-x, effort: high}\n")
				writeFile(t, ".agnostic-ai/settings/base.yaml", "model: fast\n")
				runSyncOK(t)
				want := fmt.Sprintf("%q: %q", files.key, "high")
				if native := readFile(t, files.native); !strings.Contains(native, want) {
					t.Fatalf("sync must write %s:\n%s", want, native)
				}
				if record == "none" {
					if err := os.Remove(".agnostic-ai/.sync-state"); err != nil {
						t.Fatal(err)
					}
				}

				if out, err := runCLI(t, "import", target, "--overwrite"); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}
				if spec := readOptionalFile(t, ".agnostic-ai/settings/"+files.spec); strings.Contains(spec, "high") {
					t.Errorf("%s must not gain the tier's effort:\n%s", files.spec, spec)
				}
				if lines := settingsEffortLines(t); len(lines) > 0 {
					t.Errorf("no settings spec may gain an effort the tier gives: %q", lines)
				}
				if files.overlay != "" {
					if overlay := readOptionalFile(t, files.overlay); strings.Contains(overlay, files.key) {
						t.Errorf("the overlay must not pin the tier's effort:\n%s", overlay)
					}
				}

				writeFile(t, "agnostic-ai.yaml", strings.Replace(readFile(t, "agnostic-ai.yaml"), "high", "low", 1))
				assertSyncCheckClean(t)
				want = fmt.Sprintf("%q: %q", files.key, "low")
				if native := readFile(t, files.native); !strings.Contains(native, want) {
					t.Errorf("sync must follow the tier's new effort, %s:\n%s", want, native)
				}
			})
		}
	}
}

func TestImport_KeepsANativeEffortTheTargetRejects(t *testing.T) {
	for name, tc := range map[string]struct{ target, effort, file, want string }{
		"claude max":     {"claude", "max", ".agnostic-ai/overlays/claude.settings.json", `"effortLevel": "max"`},
		"codebuddy none": {"codebuddy", "none", ".agnostic-ai/settings/codebuddy.yaml", "x-codebuddy:\n    reasoningEffort: none\n"},
		"qwen none":      {"qwen", "none", ".agnostic-ai/settings/qwen.yaml", "x-qwen:\n    model:\n        reasoningEffort: none\n"},
	} {
		t.Run(name, func(t *testing.T) {
			files := settingsEffortTargets[tc.target]
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+tc.target+"]\nbuiltins: []\nmodels:\n  fast: {default: m-x, effort: "+tc.effort+"}\n")
			writeFile(t, ".agnostic-ai/settings/base.yaml", "model: fast\n")
			runSyncOK(t)
			native := readFile(t, files.native)
			at := strings.LastIndex(native, "\n}")
			writeFile(t, files.native, native[:at]+fmt.Sprintf(",\n  %q: %q", files.key, tc.effort)+native[at:])
			if tc.target == "qwen" {
				writeFile(t, files.native, "{\n  \"model\": {\n    \"name\": \"m-x\",\n    \"reasoningEffort\": \"none\"\n  }\n}\n")
			}

			if out, err := runCLI(t, "import", tc.target, "--overwrite"); err != nil {
				t.Fatalf("import: %v\n%s", err, out)
			}
			if got := readFile(t, tc.file); !strings.Contains(got, tc.want) {
				t.Errorf("a value the target rejects must stay, want %s:\n%s", tc.want, got)
			}
		})
	}
}

func TestImport_KeepsASettingsEffortAnEarlierImportWrote(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [pi]\nbuiltins: []\nmodels:\n  fast: {default: m-x, effort: high}\n")
	writeFile(t, ".agnostic-ai/settings/base.yaml", "model: fast\n")
	writeFile(t, ".agnostic-ai/settings/pi.yaml", "effort: high\n")
	runSyncOK(t)

	if out, err := runCLI(t, "import", "pi", "--overwrite"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readFile(t, ".agnostic-ai/settings/pi.yaml"); got != "effort: high\n" {
		t.Errorf("import must keep an effort the settings spec holds:\n%s", got)
	}
}
