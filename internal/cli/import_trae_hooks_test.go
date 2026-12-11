package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// TestImportTraeHooks_RoundTripFixedPoint emits hook specs to
// `.trae/hooks.json`, wipes the source specs, imports the emitted file
// back, then re-emits. The second emit must byte-match the first.
//
// The bundle covers the three shapes the file can hold: a single
// command with a timeout, two commands sharing one matcher (which must
// collapse into one spec whose `command:` is a list, or the re-emit
// would split the group), and a `Stop` group carrying `loop_limit`.
func TestImportTraeHooks_RoundTripFixedPoint(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)

	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "edited.yaml"),
		"name: edited\nevent: PostToolUse\nmatcher: Edit\ncommand: echo edited\ntimeout: 12\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "pair.yaml"),
		"name: pair\nevent: PreToolUse\nmatcher: RunCommand\ncommand: [\"echo a\", \"echo b\"]\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "hooks", "guard.yaml"),
		"name: guard\nevent: Stop\ncommand: python3 check_tests.py\nloop_limit: 3\n")

	execCLI(t, "sync", "-t", "trae")
	first := snapshotEmitted(t, dir)
	emitted, ok := first[".trae/hooks.json"]
	if !ok {
		t.Fatalf("first emit produced no hook file: %v", keys(first))
	}
	for _, want := range []string{`"loop_limit": 3`, `"timeout": 12`, `"echo a"`, `"echo b"`} {
		if !strings.Contains(emitted, want) {
			t.Fatalf("first emit missing %q:\n%s", want, emitted)
		}
	}

	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai")); err != nil {
		t.Fatalf("wipe source specs: %v", err)
	}
	execCLI(t, "import", "trae")

	specs := readHookSpecs(t, filepath.Join(dir, ".agnostic-ai", "hooks"))
	if len(specs) != 3 {
		t.Fatalf("expected 3 hook specs, got %d: %v", len(specs), keys(specs))
	}
	joined := strings.Join(sortedValues(specs), "\n")
	for _, want := range []string{
		"event: PostToolUse", "matcher: Edit", "timeout: 12",
		"event: PreToolUse", "- echo a", "- echo b",
		"event: Stop", "loop_limit: 3", "target: trae",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("imported hook specs missing %q:\n%s", want, joined)
		}
	}

	execCLI(t, "sync", "-t", "trae")
	assertEmittedEqual(t, first, snapshotEmitted(t, dir))
}

func readHookSpecs(t *testing.T, dir string) map[string]string {
	t.Helper()
	return testutil.ReadHookSpecs(t, dir)
}

// sortedValues returns a map's values ordered by key, so assertions read
// the same on every run.
func sortedValues(m map[string]string) []string {
	names := keys(m)
	slices.Sort(names)
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, m[n])
	}
	return out
}

func TestImportTraeHooks_KeepsEachTimeoutAndLoopLimitInOrder(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [trae]\n")
	const native = `{"version":1,"hooks":{"Stop":[{"matcher":"","loop_limit":3,"hooks":[
 {"type":"command","command":"echo repeated","timeout":5},
 {"type":"command","command":"echo repeated","timeout":60},
 {"type":"command","command":"echo default"},
 {"type":"command","command":"echo last","timeout":5}]}]}}`
	path := filepath.Join(dir, ".trae", "hooks.json")
	writeFile(t, path, native)
	execCLI(t, "import", "trae")
	if names := readDirNames(t, filepath.Join(dir, ".agnostic-ai", "hooks")); len(names) != 4 {
		t.Errorf("want 4 timeout runs, got %v", names)
	}
	execCLI(t, "sync")
	first := readFile(t, path)
	var want, got struct {
		Hooks map[string][]struct {
			Matcher   string                    `json:"matcher"`
			LoopLimit int                       `json:"loop_limit"`
			Hooks     []groupedHookFixtureEntry `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(native), &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(first), &got); err != nil {
		t.Fatal(err)
	}
	for _, group := range got.Hooks["Stop"] {
		for i := range group.Hooks {
			group.Hooks[i].Command = adapters.StripHookTargetExport(group.Hooks[i].Command, "trae")
		}
	}
	if !reflect.DeepEqual(got.Hooks["Stop"], want.Hooks["Stop"]) {
		t.Errorf("per-command timeout, order, or loop_limit changed:\n%s", first)
	}
	execCLI(t, "import", "trae")
	execCLI(t, "sync")
	if next := readFile(t, path); next != first {
		t.Errorf("second round trip changed hooks:\n%s\nwant\n%s", next, first)
	}
	execCLI(t, "sync", "--check")
}
