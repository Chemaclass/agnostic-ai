package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/ledger"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// recordFlushes swaps the drive flushes for ones that note each call:
// the paths of an output flush, then the state file of a name flush.
func recordFlushes(t *testing.T, fail error) *[][]string {
	t.Helper()
	var calls [][]string
	priorOutputs, priorName := flushOutputs, flushStateName
	flushOutputs = func(paths []string) error {
		calls = append(calls, slices.Clone(paths))
		return fail
	}
	flushStateName = func(path string) error {
		calls = append(calls, []string{"name", path})
		return fail
	}
	t.Cleanup(func() { flushOutputs, flushStateName = priorOutputs, priorName })
	return &calls
}

func flushProject(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, t.TempDir())
	silence(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/rules/style.md", "Write short sentences.\n")
}

func TestSync_FlushesChangedOutputsBeforeRecordingThem(t *testing.T) {
	flushProject(t)
	var stateAtFirstFlush error
	calls := recordFlushes(t, nil)
	inner := flushOutputs
	flushOutputs = func(paths []string) error {
		if len(*calls) == 0 {
			_, stateAtFirstFlush = os.Stat(ledger.StateFilePath("."))
		}
		return inner(paths)
	}

	runSyncOK(t)

	if len(*calls) != 2 {
		t.Fatalf("sync flushed %d times, want outputs then the state file: %v", len(*calls), *calls)
	}
	if !errors.Is(stateAtFirstFlush, os.ErrNotExist) {
		t.Errorf("state file at the first flush: %v, want it not written yet", stateAtFirstFlush)
	}
	outputs := (*calls)[0]
	if !slices.Contains(outputs, "CLAUDE.md") {
		t.Errorf("first flush = %v, want the written CLAUDE.md", outputs)
	}
	for _, p := range outputs {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("first flush names %s, which sync did not write: %v", p, err)
		}
	}
	if want := []string{"name", ledger.StateFilePath(".")}; !slices.Equal((*calls)[1], want) {
		t.Errorf("second flush = %v, want %v", (*calls)[1], want)
	}
}

func TestSync_FlushCoversRemovedOutputsAndBackups(t *testing.T) {
	for _, mode := range [][]string{nil, {"--json"}} {
		t.Run(strings.Join(mode, ""), func(t *testing.T) {
			flushProject(t)
			writeFile(t, ".agnostic-ai/skills/tidy/SKILL.md", "---\nname: tidy\ndescription: Tidy up\n---\nTidy.\n")
			runSyncOK(t)
			skill := filepath.ToSlash(filepath.Join(".claude", "skills", "tidy", "SKILL.md"))
			if _, err := os.Stat(skill); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile("CLAUDE.md", []byte("my own notes\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(filepath.Join(".agnostic-ai", "skills")); err != nil {
				t.Fatal(err)
			}
			calls := recordFlushes(t, nil)

			runSyncOK(t, mode...)

			if len(*calls) == 0 {
				t.Fatal("sync did not flush")
			}
			// A flush opens each path, so either separator names the
			// file: --json passes the removed skill as the system
			// spells it.
			flushed := make([]string, len((*calls)[0]))
			for i, p := range (*calls)[0] {
				flushed[i] = filepath.ToSlash(p)
			}
			for _, want := range []string{skill, "CLAUDE.md", "CLAUDE.md.bak"} {
				if !slices.Contains(flushed, want) {
					t.Errorf("first flush = %v, want %s", flushed, want)
				}
			}
		})
	}
}

func TestSync_FlushCoversAnOutputAnAdapterDeletesWhileItEmits(t *testing.T) {
	for _, mode := range [][]string{nil, {"--json"}} {
		t.Run(strings.Join(mode, ""), func(t *testing.T) {
			testutil.Chdir(t, t.TempDir())
			silence(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [cline]\n")
			writeFile(t, ".agnostic-ai/rules/style.md", "Write short sentences.\n")
			writeFile(t, ".clinerules", "")
			calls := recordFlushes(t, nil)

			runSyncOK(t, mode...)

			if info, err := os.Stat(".clinerules"); err != nil || !info.IsDir() {
				t.Fatalf(".clinerules after sync: %v, want the rules folder", err)
			}
			if len(*calls) == 0 || !slices.Contains((*calls)[0], ".clinerules") {
				t.Errorf("flushes = %v, want the deleted .clinerules file in the first", *calls)
			}
		})
	}
}

func TestSync_UnchangedOutputsAreNotFlushed(t *testing.T) {
	flushProject(t)
	runSyncOK(t)
	calls := recordFlushes(t, nil)

	runSyncOK(t)
	runSyncOK(t, "--dry-run")
	runSyncOK(t, "--json")

	if len(*calls) != 0 {
		t.Errorf("a sync with nothing to write flushed: %v", *calls)
	}
}

func TestSync_FlushFailureFailsTheRunAndKeepsItsWrites(t *testing.T) {
	flushProject(t)
	calls := recordFlushes(t, errors.New("input/output error"))

	cmd := NewRootCmd("test")
	cmd.SetArgs([]string{"sync"})
	err := cmd.Execute()

	if err == nil || !strings.Contains(err.Error(), "sync wrote files but could not save them to disk: input/output error") {
		t.Fatalf("sync error = %v, want the flush failure", err)
	}
	if len(*calls) != 1 {
		t.Errorf("sync flushed %d times after a failed flush, want 1", len(*calls))
	}
	for _, p := range []string{"CLAUDE.md", ledger.StateFilePath(".")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s after a failed flush: %v, want it kept", p, err)
		}
	}
}

func TestSyncJSON_FlushesChangedOutputsAndTheStateFile(t *testing.T) {
	flushProject(t)
	calls := recordFlushes(t, nil)

	runSyncOK(t, "--json")

	if len(*calls) != 2 || !slices.Contains((*calls)[0], "CLAUDE.md") {
		t.Fatalf("sync --json flushes = %v, want outputs then the state file", *calls)
	}
}
