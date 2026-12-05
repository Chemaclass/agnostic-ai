package companionapp

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCompanionUpdateResult_RetriesTheFinalOutcomeAfterAWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion-update-result-test.json")
	t.Setenv(UpdateResultEnv, path)
	result := BeginUpdate("app", "0.97.0", "restarting")
	running, ok := ReadUpdateRecord(path)
	if !ok || running.Outcome != "running" {
		t.Fatalf("initial result = %+v, %v, want running", running, ok)
	}
	backup := path + ".backup"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	result.write("restarting", "restore-failed")
	failure := errors.New("the earlier app could not be restored")
	result.finish(failure)
	if result.last != running {
		t.Errorf("last result after failed writes = %+v, want %+v", result.last, running)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	result.finish(failure)
	want := running
	want.Outcome = "restore-failed"
	if got, ok := ReadUpdateRecord(path); !ok || got != want || result.last != want {
		t.Errorf("written result = %+v, %v, last = %+v, want %+v", got, ok, result.last, want)
	}
}

func TestCompanionUpdateResult_PreservesTheTerminalStepAfterAnInitialWriteFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "later")
	path := filepath.Join(dir, "companion-update-result-test.json")
	t.Setenv(UpdateResultEnv, path)
	result := BeginUpdate("terminal", "0.97.0", "upgrading")
	if result.last.Step != "" || result.last.Outcome != "" {
		t.Errorf("last result after the failed initial write = %+v, want no step or outcome", result.last)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the initial write reached the result file")
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	result.FinishTerminal(UpdateError("release-changed", errors.New("release changed")), TerminalFailure{})
	want := UpdateRecord{Version: "0.97.0", Install: "terminal", Step: "upgrading", Outcome: "release-changed"}
	if got, ok := ReadUpdateRecord(path); !ok || got != want {
		t.Errorf("terminal result = %+v, %v, want %+v", got, ok, want)
	}
}
