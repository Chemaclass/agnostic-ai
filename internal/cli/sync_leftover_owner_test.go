package cli

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// syncThenDropAgent syncs claude, cursor and codex with one agent and one
// skill, then deletes the agent spec, so each target keeps one file the
// next sync removes.
func syncThenDropAgent(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\n")
	writeFile(t, ".agnostic-ai/agents/helper.md", "---\nname: helper\ndescription: Helps\n---\nHelp.\n")
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Reviews code\n---\nReview.\n")
	writeFile(t, ".agnostic-ai/rules/no-console-log.md", "---\ndescription: No console log\nglobs: [\"**/*.ts\"]\n---\nNo console.log.\n")
	if out, err := runCLI(t, "sync", "-q"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if err := os.Remove(".agnostic-ai/agents/helper.md"); err != nil {
		t.Fatal(err)
	}
}

// The plan counted the files of a deleted spec on an internal "ledger"
// row. Each one is counted on the target that wrote it.
func TestSyncPlan_CountsRemovedFilesOnTheTargetThatWroteThem(t *testing.T) {
	syncThenDropAgent(t)
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	for _, target := range []string{"claude", "cursor", "codex"} {
		row := regexp.MustCompile(`(?m)^\[` + target + `\]\s+added: 0\s+changed: 0\s+removed: 1$`)
		if !row.MatchString(out) {
			t.Errorf("plan has no removed: 1 row for %s:\n%s", target, out)
		}
	}
	if strings.Contains(out, "ledger") {
		t.Errorf("plan names the internal ledger:\n%s", out)
	}
}

// The check named the same files under "ledger". It names the targets the
// plan does, each with its own file.
func TestSyncCheck_NamesTheTargetThatWroteEachRemovedFile(t *testing.T) {
	syncThenDropAgent(t)
	log := captureLog(t)
	if out, err := runCLI(t, "sync", "--check"); err == nil {
		t.Fatalf("sync --check passed with removed files:\n%s", out)
	}
	got := log.String()
	if strings.Contains(got, "ledger") {
		t.Errorf("check names the internal ledger:\n%s", got)
	}
	for target, path := range map[string]string{
		"claude": ".claude/agents/helper.md",
		"cursor": ".cursor/agents/helper.md",
		"codex":  ".codex/agents/helper.toml",
	} {
		block := regexp.MustCompile(`(?m)^✗ ` + target + `: drift\n    1 file no longer generated and still loaded \(run ` + "`agnostic-ai sync`" + ` to remove\):\n      - ` + regexp.QuoteMeta(path) + `$`)
		if !block.MatchString(got) {
			t.Errorf("check does not list %s under %s:\n%s", path, target, got)
		}
	}
}

// A removal is counted on its recorded writer only when that is one
// target still configured. A shared file, one whose writer left targets,
// and one with no record stay on a row of their own under a plain name.
func TestLeftoversByOwner_KeepsUnclaimedFilesUnderAPlainName(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude", "codex", "factory"}}
	state := syncStateFile{OutputTargets: map[string][]string{
		".claude/agents/old.md":       {"claude"},
		".agents/skills/old/SKILL.md": {"codex", "factory"},
		".windsurf/rules/old.md":      {"windsurf"},
	}}
	reports := []driftReport{{Target: "claude"}, {Target: "codex"}, {Target: "factory"}}
	leftover := []string{".agents/skills/old/SKILL.md", ".windsurf/rules/old.md", "AGENTS.md", ".claude/agents/old.md"}
	ledger := driftReport{Target: ledgerReport, Leftover: leftover}
	ledger.owners = leftoverOwners(cfg, state, leftover)
	got := leftoversByOwner(append(slices.Clone(reports), ledger))

	if want := map[string]string{".claude/agents/old.md": "claude"}; !maps.Equal(ledger.owners, want) {
		t.Errorf("owners = %v, want %v", ledger.owners, want)
	}
	last := got[len(got)-1]
	if last.Target != leftoverRowName || !slices.Equal(last.Leftover, leftover[:3]) {
		t.Errorf("unclaimed row = %s %v, want %s %v", last.Target, last.Leftover, leftoverRowName, leftover[:3])
	}
	if !slices.Equal(got[0].Leftover, []string{".claude/agents/old.md"}) {
		t.Errorf("claude leftovers = %v", got[0].Leftover)
	}
	if len(reports[0].Leftover) != 0 {
		t.Errorf("leftoversByOwner changed the reports it was given: %v", reports[0].Leftover)
	}
}

// planAfterDroppingSkill syncs config with one skill, deletes the skill
// spec, and returns the plan.
func planAfterDroppingSkill(t *testing.T, config string) string {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", config)
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Reviews code\n---\nReview.\n")
	if out, err := runCLI(t, "sync", "-q"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if err := os.RemoveAll(".agnostic-ai/skills/review"); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	return out
}

// Factory and Codex both wrote the one .agents/skills/ file, so its
// removal is neither target's alone.
func TestSyncPlan_KeepsASharedFolderRemovalOffEitherTarget(t *testing.T) {
	out := planAfterDroppingSkill(t, "version: 1\ntargets: [factory, codex]\n")
	if !regexp.MustCompile(`(?m)^\[no longer generated\]\s+added: 0\s+changed: 0\s+removed: 1$`).MatchString(out) {
		t.Errorf("plan does not keep the shared skill on its own row:\n%s", out)
	}
	if regexp.MustCompile(`(?m)^\[(codex|factory)\].*removed`).MatchString(out) {
		t.Errorf("plan counts the shared skill on one target:\n%s", out)
	}
}

// A file in a configured folder outside any dot folder is counted on the
// target that wrote it.
func TestSyncPlan_CountsARemovalInAConfiguredFolderOnItsTarget(t *testing.T) {
	out := planAfterDroppingSkill(t, "version: 1\ntargets: [claude]\noutputs:\n  claude:\n    skills-dir: custom/skills\n")
	if !regexp.MustCompile(`(?m)^\[claude\]\s+added: 0\s+changed: 0\s+removed: 1$`).MatchString(out) {
		t.Errorf("plan does not count custom/skills on claude:\n%s", out)
	}
}

// Grouping copies what it changes, so the reports JSON and --fix use keep
// every file where it was.
func TestLeftoversByOwner_LeavesTheInputReportsUnchanged(t *testing.T) {
	reports := []driftReport{
		{Target: "claude", Leftover: make([]string, 1, 8), Stale: make([]adapters.CapturedFile, 1, 8), Orphaned: make([]string, 1, 8)},
		{
			Target:         ledgerReport,
			Leftover:       []string{"a", "b"},
			Stale:          []adapters.CapturedFile{{Path: "c"}},
			Orphaned:       []string{"d"},
			releasedMerged: map[string]bool{"c": true},
			owners:         map[string]string{"a": "claude", "b": "claude", "c": "claude", "d": "claude"},
		},
	}
	reports[0].Leftover[0], reports[0].Stale[0].Path, reports[0].Orphaned[0] = "x", "y", "z"
	snapshot := func() string {
		r := reports[0]
		return fmt.Sprintf("%#v %v %v %v", reports, r.Leftover[:cap(r.Leftover)], r.Stale[:cap(r.Stale)], r.Orphaned[:cap(r.Orphaned)])
	}
	before := snapshot()
	got := leftoversByOwner(reports)
	if after := snapshot(); after != before {
		t.Errorf("input changed:\nbefore %s\nafter  %s", before, after)
	}
	if !slices.Equal(got[0].Leftover, []string{"x", "a", "b"}) || len(got[0].Stale) != 2 || !slices.Equal(got[0].Orphaned, []string{"z", "d"}) || !got[0].releasedMerged["c"] {
		t.Errorf("claude row = %+v", got[0])
	}
	if len(got) != 1 {
		t.Errorf("an emptied ledger row stayed: %+v", got)
	}
}

// planRow returns the plan line of row, or "" when the plan has none.
func planRow(out, row string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "["+row+"]") {
			return line
		}
	}
	return ""
}

// Factory wrote the skill. Codex writes the same folder but never wrote
// this file, so Factory's removal is not counted on codex.
func TestSyncPlan_KeepsARemovedTargetsFileOffTheTargetThatReplacedIt(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [factory]\n")
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Reviews code\n---\nReview.\n")
	if out, err := runCLI(t, "sync", "-q"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\n")
	if err := os.RemoveAll(".agnostic-ai/skills/review"); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	if strings.Contains(planRow(out, "codex"), "removed") {
		t.Errorf("plan counts factory's skill on codex:\n%s", out)
	}
	if !strings.Contains(planRow(out, leftoverRowName), "removed:") {
		t.Errorf("plan has no %s row for factory's skill:\n%s", leftoverRowName, out)
	}
}

// Copilot wrote the opt-in root .mcp.json, which claude also writes by
// default. The removal is copilot's.
func TestSyncPlan_CountsACopilotRootMCPRemovalOnCopilot(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, copilot]\noutputs:\n  copilot:\n    root-mcp-file: .mcp.json\n")
	writeFile(t, ".agnostic-ai/mcps/only.yaml", "name: only\ndescription: Copilot only.\ncommand: example-server\ntarget: copilot\n")
	if out, err := runCLI(t, "sync", "-q"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if err := os.Remove(".agnostic-ai/mcps/only.yaml"); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	if strings.Contains(planRow(out, "claude"), "removed") {
		t.Errorf("plan counts copilot's root MCP file on claude:\n%s", out)
	}
	if !strings.Contains(planRow(out, "copilot"), "removed:") {
		t.Errorf("plan does not count the root MCP file on copilot:\n%s", out)
	}
}

// A ledger from before writers were recorded names no writer, so the
// plan says the files are no longer generated without naming a target.
func TestSyncPlan_KeepsRemovalsWithNoRecordedWriterOnTheirOwnRow(t *testing.T) {
	syncThenDropAgent(t)
	state := readStateFile(".")
	state.OutputTargets = nil
	if err := replaceStateFile(".", state); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	if !regexp.MustCompile(`removed: 3$`).MatchString(planRow(out, leftoverRowName)) {
		t.Errorf("plan does not keep the three files on the %s row:\n%s", leftoverRowName, out)
	}
	for _, target := range []string{"claude", "cursor", "codex"} {
		if strings.Contains(planRow(out, target), "removed") {
			t.Errorf("plan names %s with no recorded writer:\n%s", target, out)
		}
	}
}

// The writers survive the commands that rewrite the ledger: an import,
// and a partial sync that carries the other targets' records forward
// (reconcilePartialLedger).
func TestSyncState_KeepsTheRecordedWritersAcrossLedgerRewrites(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, codex]\n")
	writeFile(t, ".agnostic-ai/agents/helper.md", "---\nname: helper\ndescription: Helps\n---\nHelp.\n")
	// The JSON sync records writers as the text one does.
	if out, err := runCLI(t, "sync", "--json"); err != nil {
		t.Fatalf("sync --json: %v\n%s", err, out)
	}
	want := readStateFile(".").OutputTargets
	if !slices.Equal(want[filepath.FromSlash(".claude/agents/helper.md")], []string{"claude"}) || !slices.Equal(want[filepath.FromSlash(".codex/agents/helper.toml")], []string{"codex"}) {
		t.Fatalf("sync recorded writers %v", want)
	}
	writeFile(t, ".claude/agents/mine.md", "---\nname: mine\ndescription: Mine\n---\nMine.\n")
	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readStateFile(".").OutputTargets; !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("import changed the writers:\n got %v\nwant %v", got, want)
	}
	if out, err := runCLI(t, "sync", "-q", "--only", "claude"); err != nil {
		t.Fatalf("sync --only claude: %v\n%s", err, out)
	}
	got := readStateFile(".").OutputTargets
	if !slices.Equal(got[filepath.FromSlash(".codex/agents/helper.toml")], []string{"codex"}) || !slices.Equal(got[filepath.FromSlash(".claude/agents/mine.md")], []string{"claude"}) {
		t.Errorf("partial sync lost or missed writers: %v", got)
	}
}

// A partial sync of codex rewrites the skill Factory and Codex share. It
// keeps Factory as a writer, so the skill's removal stays shared.
func TestSyncPlan_KeepsASharedWriterAcrossAPartialSync(t *testing.T) {
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [factory, codex]\n")
	writeFile(t, ".agnostic-ai/skills/review/SKILL.md", "---\nname: review\ndescription: Reviews code\n---\nReview.\n")
	if out, err := runCLI(t, "sync", "-q"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "sync", "-q", "--only", "codex"); err != nil {
		t.Fatalf("sync --only codex: %v\n%s", err, out)
	}
	if err := os.RemoveAll(".agnostic-ai/skills/review"); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	if strings.Contains(planRow(out, "codex"), "removed") || !strings.Contains(planRow(out, leftoverRowName), "removed: 1") {
		t.Errorf("plan does not keep the shared skill on the %s row:\n%s", leftoverRowName, out)
	}
}

// syncThenMove syncs with first as the config, rewrites it to second, and
// returns the plan. The first sync runs with syncArgs.
func syncThenMove(t *testing.T, first, second string, syncArgs ...string) string {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	isolateGit(t)
	writeFile(t, "agnostic-ai.yaml", first)
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# Project\n\nBe kind.\n")
	if len(syncArgs) == 0 {
		syncArgs = []string{"-q"}
	}
	if out, err := runCLI(t, append([]string{"sync"}, syncArgs...)...); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, "agnostic-ai.yaml", second)
	out, err := runCLI(t, "sync", "--plan")
	if err != nil {
		t.Fatalf("sync --plan: %v\n%s", err, out)
	}
	return out
}

// Claude alone read the instructions file it moved away from, so that
// file's removal is claude's, whether the text or the JSON sync wrote it.
func TestSyncPlan_CountsAMovedEntryPointOnItsOnlyReader(t *testing.T) {
	for _, args := range [][]string{{"-q"}, {"--json"}} {
		t.Run(args[0], func(t *testing.T) {
			out := syncThenMove(t,
				"version: 1\ntargets: [claude]\noutputs:\n  claude:\n    file: notes/one.md\n",
				"version: 1\ntargets: [claude]\noutputs:\n  claude:\n    file: notes/two.md\n", args...)
			if !regexp.MustCompile(`removed: 1$`).MatchString(planRow(out, "claude")) {
				t.Errorf("plan does not count notes/one.md on claude:\n%s", out)
			}
		})
	}
}

// Claude and Codex both read one instructions file, as tools share
// AGENTS.md. Once both move off it, its removal is neither target's alone.
func TestSyncPlan_KeepsASharedEntryPointOnItsOwnRow(t *testing.T) {
	out := syncThenMove(t,
		"version: 1\ntargets: [claude, codex]\noutputs:\n  claude:\n    file: notes/shared.md\n  codex:\n    file: notes/shared.md\n",
		"version: 1\ntargets: [claude, codex]\n")
	if strings.Contains(planRow(out, "claude"), "removed") || strings.Contains(planRow(out, "codex"), "removed") {
		t.Errorf("plan counts the shared instructions file on one target:\n%s", out)
	}
	if !strings.Contains(planRow(out, leftoverRowName), "removed: 1") {
		t.Errorf("plan has no %s row for the shared instructions file:\n%s", leftoverRowName, out)
	}
}

// The writers follow the ledger's other path fields: an older spelling
// of a path joins its clean one, and an entry outside the project goes.
func TestSyncState_RespellsAndFiltersTheRecordedWriters(t *testing.T) {
	root := t.TempDir()
	s := syncStateFile{OutputTargets: map[string][]string{
		"./AGENTS.md": {"codex"},
		"AGENTS.md":   {"claude"},
		"../x.md":     {"claude"},
	}}
	prev := ledgerWarnOut
	ledgerWarnOut = io.Discard
	t.Cleanup(func() { ledgerWarnOut = prev })
	s.dropEscapingEntries(root, ".sync-state")
	s.mergeSpellings(root, func(p string) string { return strings.TrimPrefix(p, "./") })
	if want := map[string][]string{"AGENTS.md": {"claude", "codex"}}; !maps.EqualFunc(s.OutputTargets, want, slices.Equal) {
		t.Errorf("writers = %v, want %v", s.OutputTargets, want)
	}
}
