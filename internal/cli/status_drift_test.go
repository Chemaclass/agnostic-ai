package cli

import (
	"encoding/json"
	"testing"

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

	r, err := gatherStatus(".")
	if err != nil {
		t.Fatal(err)
	}
	if r.DriftFiles != 1 {
		t.Errorf("DriftFiles = %d, want 1 for the stale AGENTS.md", r.DriftFiles)
	}
}

func TestStatus_DriftMatchesSyncCheckJSON(t *testing.T) {
	unsynced := func(t *testing.T) {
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

			r, err := gatherStatus(".")
			if err != nil {
				t.Fatal(err)
			}
			if r.DriftFiles != len(paths) {
				t.Errorf("DriftFiles = %d, sync --check lists %d files: %v", r.DriftFiles, len(paths), paths)
			}
		})
	}
}
