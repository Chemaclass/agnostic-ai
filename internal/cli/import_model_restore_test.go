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
	overlay, err := os.ReadFile(codexOverlayRelPath())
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
			if overlay := readFile(t, codexOverlayRelPath()); !strings.Contains(overlay, `model = "gpt-6.1-sol"`) {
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
	if overlay := readFile(t, codexOverlayRelPath()); !strings.Contains(overlay, `model = "gpt-9-nova"`) {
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
	writeFile(t, codexOverlayRelPath(), overlay)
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
			if got := readFile(t, codexOverlayRelPath()); got != tc.overlay {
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
	if got := readFile(t, codexOverlayRelPath()); got != "model = \"gpt-6.2-sol\"\n" {
		t.Errorf("the overlay line takes the native id:\n%s", got)
	}
	if !strings.Contains(out, `pins model = "gpt-6.2-sol"`) || strings.Contains(out, "gpt-6.1-sol") {
		t.Errorf("the note must name the id the overlay holds now:\n%s", out)
	}
}
