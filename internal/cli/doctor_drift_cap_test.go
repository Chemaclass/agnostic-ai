package cli

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// runDoctorWithLog runs doctor with the report and the drift lines, which
// go to the log sink, in one buffer.
func runDoctorWithLog(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	previous := logOut
	logOut = &out
	t.Cleanup(func() { logOut = previous })
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"doctor"}, args...))
	err := root.Execute()
	return out.String(), err
}

func driftPathLines(out string) int {
	return strings.Count(filepath.ToSlash(out), ".claude/rules/rule-")
}

// An unsynced clone has every generated file missing. doctor names the
// first ten and counts the rest, so the next step stays on screen.
func TestDoctor_CapsTheMissingFileListUnlessVerbose(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	for i := range 25 {
		name := fmt.Sprintf("rule-%02d", i)
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", name+".md"), "---\nname: "+name+"\nglobs: \"*.go\"\n---\nbody\n")
	}

	out, err := runDoctorWithLog(t, "--checks", "project")
	if err == nil {
		t.Fatalf("missing files are drift and must fail doctor:\n%s", out)
	}
	if !strings.Contains(out, "25 files missing") {
		t.Fatalf("expected 25 missing files:\n%s", out)
	}
	if got := driftPathLines(out); got != 10 {
		t.Errorf("doctor listed %d paths, want the first 10:\n%s", got, out)
	}
	if !strings.Contains(out, "      ... and 15 more (-v lists all)\n") {
		t.Errorf("doctor did not count the paths it left out:\n%s", out)
	}

	verbose, _ := runDoctorWithLog(t, "--checks", "project", "-v")
	if got := driftPathLines(verbose); got != 25 || strings.Contains(verbose, "more (-v lists all)") {
		t.Errorf("doctor -v listed %d paths, want all 25:\n%s", got, verbose)
	}

	asJSON, _ := runDoctorWithLog(t, "--checks", "project", "--json")
	if got := driftPathLines(asJSON); got != 25 {
		t.Errorf("doctor --json listed %d missing files, want all 25:\n%s", got, asJSON)
	}
}

// sync --check shares the drift printer and keeps the full list.
func TestSyncCheck_KeepsTheFullMissingFileList(t *testing.T) {
	dir := testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	for i := range 25 {
		name := fmt.Sprintf("rule-%02d", i)
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", name+".md"), "---\nname: "+name+"\nglobs: \"*.go\"\n---\nbody\n")
	}
	var out bytes.Buffer
	previous := logOut
	logOut = &out
	t.Cleanup(func() { logOut = previous })

	_, _ = runCLI(t, "sync", "--check")

	if got := driftPathLines(out.String()); got != 25 {
		t.Errorf("sync --check listed %d paths, want all 25:\n%s", got, out.String())
	}
}
