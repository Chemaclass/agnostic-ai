package cli

import (
	"fmt"
	"maps"
	"os"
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

// A path two targets write beside, one no configured target writes near,
// and a scope document get no owner, so they stay on a row of their own
// under a plain name.
func TestLeftoversByOwner_KeepsUnclaimedFilesUnderAPlainName(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude", "codex", "cursor"}}
	skill := adapters.CapturedFile{Path: ".agents/skills/review/SKILL.md"}
	reports := []driftReport{
		{Target: "claude", Current: []adapters.CapturedFile{{Path: ".claude/skills/review/SKILL.md"}}},
		{Target: "codex", Current: []adapters.CapturedFile{skill}},
		{Target: "cursor", Current: []adapters.CapturedFile{skill}},
	}
	leftover := []string{".agents/skills/old/SKILL.md", ".windsurf/rules/old.md", "services/api/AGENTS.md", ".claude/agents/old.md"}
	ledger := driftReport{Target: ledgerReport, Leftover: leftover}
	ledger.owners = leftoverOwners(cfg, reports, leftover)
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
