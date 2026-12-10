package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// staleSharedInstructionsProject syncs three tools, adds a rule, then
// syncs only claude, which leaves AGENTS.md out of date.
func staleSharedInstructionsProject(t *testing.T) {
	t.Helper()
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\n")
	execCLI(t, "sync", "--all")
	writeFile(t, ".agnostic-ai/rules/second.md", "---\ndescription: Second\n---\nSecond rule.\n")
	execCLI(t, "sync", "-t", "claude")
}

// The shared instruction files are what `sync --check` reports under the
// agnostic-ai target, so status must count them too (#4191).
func TestStatus_CountsAStaleSharedInstructionsFile(t *testing.T) {
	staleSharedInstructionsProject(t)

	r, err := gatherStatusWithRequirements(".", requirementOptions{}, defaultOutput())
	if err != nil {
		t.Fatal(err)
	}
	if r.DriftFiles != 1 {
		t.Errorf("DriftFiles = %d, want 1 for the stale AGENTS.md", r.DriftFiles)
	}
}

func TestStatus_DriftMatchesSyncCheckJSON(t *testing.T) {
	unsynced := func(t *testing.T) {
		t.Helper()
		t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
		testutil.TempCwd(t)
		silence(t)
		writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude, cursor, codex]\n")
		writeFile(t, ".agnostic-ai/rules/first.md", "---\ndescription: First\n---\nFirst rule.\n")
	}
	for name, setup := range map[string]func(t *testing.T){
		"never synced":              unsynced,
		"stale shared instructions": staleSharedInstructionsProject,
		"file shared by targets":    syncSharedSkillThenEdit,
		"in sync": func(t *testing.T) {
			t.Helper()
			unsynced(t)
			execCLI(t, "sync", "--all")
		},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			out, _ := runCLI(t, "sync", "--check", "--json")
			var check struct {
				Writes []struct {
					Path string `json:"path"`
				} `json:"writes"`
			}
			if err := json.Unmarshal([]byte(out), &check); err != nil {
				t.Fatalf("sync --check --json: %v\n%s", err, out)
			}
			paths := map[string]bool{}
			for _, w := range check.Writes {
				paths[w.Path] = true
			}

			r, err := gatherStatusWithRequirements(".", requirementOptions{}, defaultOutput())
			if err != nil {
				t.Fatal(err)
			}
			if r.DriftFiles != len(paths) {
				t.Errorf("DriftFiles = %d, sync --check lists %d files: %v", r.DriftFiles, len(paths), paths)
			}
		})
	}
}

// statusValueOffsets maps each label of the status block to the column
// its value starts in. Lines that are not "Label: value" are left out.
func statusValueOffsets(out string) map[string]int {
	offsets := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		label, value, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") || strings.TrimSpace(value) == "" {
			continue
		}
		offsets[label] = len(line) - len(strings.TrimLeft(value, " "))
	}
	return offsets
}

func TestStatus_ValuesStartInOneColumn(t *testing.T) {
	staleSharedInstructionsProject(t)

	out, err := runCLI(t, "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	offsets := statusValueOffsets(out)
	for _, label := range []string{"Project", "Layers", "Specs", "Targets", "Last sync", "Drift"} {
		if offsets[label] != offsets["Last sync"] || offsets[label] == 0 {
			t.Errorf("%s value starts in column %d, Last sync in %d:\n%s", label, offsets[label], offsets["Last sync"], out)
		}
	}
}

func TestStatus_EmptyTargetsWarnsAfterTheBlock(t *testing.T) {
	syncedEmptyTargetsProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: []\n")

	out, err := runCLI(t, "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	warning, drift := strings.Index(out, "targets lists no tool"), strings.Index(out, "Drift:")
	if warning < drift || drift < 0 {
		t.Errorf("the warning must follow the Drift line:\n%s", out)
	}
}

// Three parsers of one state file can disagree, so a status run reads it
// once and hands that read to the code that needs it (#4191).
func TestStatus_ReadsTheStateFileOnce(t *testing.T) {
	staleSharedInstructionsProject(t)
	reads := 0
	read := readStateBytes
	readStateBytes = func(path string, files projectfs.Access) ([]byte, error) {
		reads++
		return read(path, files)
	}
	t.Cleanup(func() { readStateBytes = read })

	out, err := runCLI(t, "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if reads != 1 {
		t.Errorf("status read the state file %d times, want 1", reads)
	}
	if !strings.Contains(out, "(2 files changed)") {
		t.Errorf("status lost the last sync's file count:\n%s", out)
	}
}

func TestStatus_EmptyTargetsNeverSyncedShowsNoDrift(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: []\n")
	writeFile(t, ".agnostic-ai/rules/first.md", "---\ndescription: First\n---\nFirst rule.\n")

	r, err := gatherStatusWithRequirements(".", requirementOptions{}, defaultOutput())
	if err != nil {
		t.Fatal(err)
	}
	if r.DriftFiles != 0 {
		t.Errorf("DriftFiles = %d, want 0: sync writes nothing while targets is empty", r.DriftFiles)
	}
}

func TestStatus_ReportsOnAProjectWhoseHookEventSyncRefuses(t *testing.T) {
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	testutil.TempCwd(t)
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/hooks/guard.yaml", "event: PreToolUze\nmatcher: Bash\ncommand: echo hi\n")

	if _, err := runCLI(t, "sync", "--check"); err == nil {
		t.Fatal("sync --check accepted the misspelled hook event; the test needs a spec sync refuses")
	}
	if _, err := gatherStatusWithRequirements(".", requirementOptions{}, defaultOutput()); err != nil {
		t.Errorf("status failed on a project sync refuses: %v", err)
	}
}
