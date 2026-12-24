package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestFailedUpdateAfterRestart_UsesOnlyTheCurrentStructuredAttempt(t *testing.T) {
	withVersion(t, "0.96.0")
	dir := t.TempDir()
	path := filepath.Join(dir, "companion-update.log")

	old := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)
	current := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)
	if err := os.WriteFile(path, []byte(current.logMarker()+"\nDownloading agnostic-ai 0.97.0.\nRestarting the companion.\nCould not restore the earlier companion.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if old.File == current.File {
		t.Fatal("retry used the same result file")
	}
	writeUpdateResult(t, old.path(dir), updateResult{old.Version, old.Install, updateRestarting, "restore-failed"})
	if _, err := old.markShown(dir); err != nil {
		t.Fatal(err)
	}
	writeUpdateResult(t, current.path(dir), updateResult{"0.98.0", current.Install, updateRestarting, "restore-failed"})
	if got := failedUpdateAfterRestart(path, false); got.State != updateIdle {
		t.Errorf("a different release's result produced %+v", got)
	}

	writeUpdateResult(t, current.path(dir), updateResult{current.Version, current.Install, updateRestarting, "updated-app-restored"})
	want := updateStatus{State: updateFailed, Version: current.Version, Reason: "the updated companion could not start, so the earlier one was restored", Log: path}
	if got := failedUpdateAfterRestart(path, false); got != want {
		t.Errorf("first start = %+v, want %+v", got, want)
	}
	if got := failedUpdateAfterRestart(path, false); got.State != updateIdle {
		t.Errorf("second start = %+v, want idle", got)
	}
}

func TestFailedUpdateAfterRestart_IgnoresTheLogOfAnUpdaterThatWroteNoResult(t *testing.T) {
	withVersion(t, "0.96.0")
	const appLog = "Downloading agnostic-ai 0.97.0.\nRestarting the companion.\nCould not replace the companion app.\n"
	const terminalLog = "Updating the terminal companion to 0.97.0.\nCould not install the updated companion: archive is missing\n"
	for _, tc := range []struct {
		name, log, attempt string
		terminal           bool
	}{
		{name: "app with an empty result", log: appLog, attempt: updateAppInstall},
		{name: "terminal with an empty result", log: terminalLog, attempt: updateTerminalInstall, terminal: true},
		{name: "app with no attempt", log: appLog},
		{name: "terminal with no attempt", log: terminalLog, terminal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "companion-update.log")
			log := tc.log
			if tc.attempt != "" {
				log = startResultAttempt(t, dir, "0.97.0", tc.attempt, false).logMarker() + "\n" + log
			}
			if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
				t.Fatal(err)
			}

			if got := failedUpdateAfterRestart(path, tc.terminal); got != (updateStatus{State: updateIdle}) {
				t.Errorf("status = %+v, want idle", got)
			}
		})
	}
}

func TestFailedUpdateAfterRestart_IgnoresAnAttemptWhoseLogAnotherUpdateReplaced(t *testing.T) {
	withVersion(t, "0.96.0")
	dir := t.TempDir()
	path := filepath.Join(dir, "companion-update.log")
	attempt := startResultAttempt(t, dir, "0.97.0", updateTerminalInstall, false)
	writeUpdateResult(t, attempt.path(dir), updateResult{attempt.Version, attempt.Install, "upgrading", "install-failed"})
	if err := os.WriteFile(path, []byte("Updating the terminal companion to 0.98.0.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := failedUpdateAfterRestart(path, true); got != (updateStatus{State: updateIdle}) {
		t.Errorf("status = %+v, want idle", got)
	}
	if attempt.shown(dir) {
		t.Error("the replaced attempt was marked as shown")
	}
}

func TestFailedUpdateAfterRestart_PendingResultUsesTheRunningAppVersion(t *testing.T) {
	for _, tc := range []struct {
		current, step, want string
	}{
		{"0.96.0", updateRestarting, updateFailed},
		{"0.96.0", updateVerifying, updateIdle},
		{"0.97.0", updateRestarting, updateIdle},
		{"0.98.0", updateRestarting, updateIdle},
	} {
		t.Run(tc.current+"/"+tc.step, func(t *testing.T) {
			withVersion(t, tc.current)
			dir := t.TempDir()
			attempt := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)
			writeUpdateResult(t, attempt.path(dir), updateResult{attempt.Version, attempt.Install, tc.step, "running"})

			got := failedUpdateAfterRestart(filepath.Join(dir, "companion-update.log"), false)
			if got.State != tc.want {
				t.Errorf("status = %+v, want %s", got, tc.want)
			}
			if saved := attempt.shown(dir); saved != (tc.want == updateFailed) {
				t.Errorf("shown = %v, want %v", saved, tc.want == updateFailed)
			}
		})
	}
}

func TestFailedUpdateAfterRestart_PreservesTheNPMIntent(t *testing.T) {
	withVersion(t, "0.96.0")
	dir := t.TempDir()
	attempt := startResultAttempt(t, dir, "0.97.0", updateTerminalInstall, true)
	writeUpdateResult(t, attempt.path(dir), updateResult{attempt.Version, attempt.Install, "upgrading", "npm-not-started"})
	path := filepath.Join(dir, "companion-update.log")
	if got := failedUpdateAfterRestart(path, false); got.State != updateIdle {
		t.Errorf("app install recovered terminal result %+v", got)
	}
	if got := failedUpdateAfterRestart(path, true); got.State != updateFailed || !got.Manual || got.Command != "" || got.Reason != "the package manager could not run from the companion" {
		t.Errorf("terminal recovery = %+v, want a fresh check and the npm failure", got)
	}
}

func TestTerminalUpdate_StructuredResultPreservesTheConfirmedOfferPolicy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake updater is a shell script")
	}
	withVersion(t, "0.96.0")
	const targeted = "'/tmp/npm prefix A/bin/agnostic-ai' upgrade"
	for _, tc := range []struct {
		outcome, state, command, reason, result string
		manual                                  bool
	}{
		{outcome: "npm-not-started", state: updateFailed, command: targeted, reason: "the package manager could not run from the companion"},
		{outcome: "package-manager-unavailable", state: updateFailed, manual: true, reason: "the package manager could not run from the companion"},
		{outcome: "release-changed", state: updateIdle, result: updateReleaseChanged, reason: "The release changed. Check for updates again."},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			s, feed, _ := updateShell(t, "0.97.0", nil)
			c := s.appCommands
			c.app = ""
			c.current = updateStatus{State: updateAvailable, Version: "0.97.0", Command: targeted}
			script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' '{"version":"0.97.0","install":"terminal","step":"upgrading","outcome":"%s"}' > "$AGNOSTIC_AI_COMPANION_UPDATE_RESULT"
echo 'A package manager diagnostic. The wording can change.'
exit 1
`, tc.outcome)
			if err := os.WriteFile(c.command, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}

			c.update("0.97.0")

			if got := feed.last(); got.State != tc.state || got.Manual != tc.manual || got.Command != tc.command || got.Reason != tc.reason || got.Result != tc.result {
				t.Errorf("status = %+v", got)
			}
			if got := failedUpdateAfterRestart(c.logPath(), true); got.State != updateIdle {
				t.Errorf("the failure was already shown, got %+v after restarting", got)
			}
		})
	}
}

// runningUpdater starts an updater the way the app does, then lets go of
// its log as an app does that quits.
func runningUpdater(t *testing.T, path string) (end func()) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("one-click updates are unavailable on Windows")
	}
	file, err := openUpdateLog(path)
	if err != nil {
		t.Fatal(err)
	}
	updater := exec.Command("sleep", "60")
	updater.Stdout = file
	if err := updater.Start(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	end = sync.OnceFunc(func() {
		_ = updater.Process.Kill()
		_ = updater.Wait()
	})
	t.Cleanup(end)
	return end
}

func TestOpenUpdateLog_RefusesWhileAnEarlierUpdaterRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion-update.log")
	end := runningUpdater(t, path)

	if _, err := openUpdateLog(path); !errors.Is(err, errUpdateRunning) {
		t.Errorf("while the earlier updater runs: %v, want %v", err, errUpdateRunning)
	}

	end()
	// macOS lets go of an ended process's lock a moment after it reports the end.
	waitFor(t, "the log to be free after the earlier updater ended", func() bool {
		file, err := openUpdateLog(path)
		if errors.Is(err, errUpdateRunning) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
		return true
	})
}

func TestStartUpdate_LeavesAnUpdateThatStillRunsAlone(t *testing.T) {
	s, feed, _ := updateShell(t, "0.97.0", nil)
	s.appCommands.checkUpdates(t.Context())
	log := s.appCommands.logPath()
	runningUpdater(t, log)
	dir := filepath.Dir(log)
	first := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)

	if rec := post(s, "/api/update/start"); rec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/update/start = %d %s", rec.Code, rec.Body)
	}

	waitFor(t, "the update to fail", func() bool { return feed.last().State == updateFailed })
	if got, want := feed.last().Reason, "another update is running. Wait for it to finish"; got != want {
		t.Errorf("reason = %q, want %q", got, want)
	}
	if got := readUpdateAttempt(dir); got != first {
		t.Errorf("current attempt = %+v, want the first one's %+v", got, first)
	}
	if _, err := os.Stat(first.path(dir)); err != nil {
		t.Errorf("the first update's result file: %v", err)
	}
}

func TestOpenUpdateLog_ReplacesAClosedLogBeforeOpeningIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "companion-update.log")
	if err := os.WriteFile(path, []byte("earlier attempt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	current, err := openUpdateLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = current.Close() })
	if _, err := current.WriteString("current attempt\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "current attempt\n" {
		t.Errorf("log = %q, %v, want the current attempt's log", got, err)
	}
}

func TestUpdateAttempt_IgnoresAnOversizedResult(t *testing.T) {
	withVersion(t, "0.96.0")
	dir := t.TempDir()
	attempt := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)
	result := `{"version":"0.97.0","install":"app","step":"restarting","outcome":"restore-failed"}`
	if err := os.WriteFile(attempt.path(dir), []byte(result+strings.Repeat(" ", updateRecordLimit)), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "companion-update.log")
	if got := failedUpdateAfterRestart(path, false); got.State != updateIdle {
		t.Errorf("oversized result produced %+v", got)
	}
}

func startResultAttempt(t *testing.T, dir, next, install string, targetedNPM bool) updateAttempt {
	t.Helper()
	attempt, err := newUpdateAttempt(dir, next, install, targetedNPM)
	if err != nil {
		t.Fatal(err)
	}
	return attempt
}

func writeUpdateResult(t *testing.T, path string, result updateResult) {
	t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFailedUpdateAfterRestart_AResultLeftRunningAtTheRestartIsAFailure(t *testing.T) {
	for _, tc := range []struct {
		name, current, install, step, want string
	}{
		{"terminal, the earlier version runs", "0.96.0", updateTerminalInstall, updateRestarting, updateFailed},
		{"terminal, the new version runs", "0.97.0", updateTerminalInstall, updateRestarting, updateIdle},
		{"terminal, still upgrading the CLI", "0.96.0", updateTerminalInstall, "upgrading", updateIdle},
		{"app, the earlier version runs", "0.96.0", updateAppInstall, updateRestarting, updateFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withVersion(t, tc.current)
			dir := t.TempDir()
			path := filepath.Join(dir, "companion-update.log")
			attempt := startResultAttempt(t, dir, "0.97.0", tc.install, false)
			writeUpdateResult(t, attempt.path(dir), updateResult{attempt.Version, attempt.Install, tc.step, "running"})
			terminal := tc.install == updateTerminalInstall

			want := updateStatus{State: updateIdle}
			if tc.want == updateFailed {
				want = updateStatus{State: updateFailed, Version: "0.97.0", Reason: "the update command failed", Log: path}
				if terminal {
					want.Command = upgradeCommand
				}
			}
			if got := failedUpdateAfterRestart(path, terminal); got != want {
				t.Errorf("first start = %+v, want %+v", got, want)
			}
			if got := failedUpdateAfterRestart(path, terminal); got.State != updateIdle {
				t.Errorf("second start = %+v, want idle", got)
			}
		})
	}
}

func TestFailedUpdateAfterRestart_AMissingResultReadsLikeAnEmptyOne(t *testing.T) {
	withVersion(t, "0.96.0")
	dir := t.TempDir()
	attempt := startResultAttempt(t, dir, "0.97.0", updateTerminalInstall, false)
	if err := os.Remove(attempt.path(dir)); err != nil {
		t.Fatal(err)
	}
	if got := attempt.result(dir); got != (updateResult{}) {
		t.Errorf("result = %+v, want none", got)
	}
	if got := failedUpdateAfterRestart(filepath.Join(dir, "companion-update.log"), true); got != (updateStatus{State: updateIdle}) {
		t.Errorf("status = %+v, want idle", got)
	}
}

func TestNewUpdateAttempt_RemovesTheResultFilesOfEveryEarlierAttempt(t *testing.T) {
	dir := t.TempDir()
	older := startResultAttempt(t, dir, "0.97.0", updateAppInstall, false)
	previous := startResultAttempt(t, dir, "0.98.0", updateAppInstall, false)
	// An updater from the older attempt writes its result late.
	writeUpdateResult(t, older.path(dir), updateResult{older.Version, older.Install, updateRestarting, "restore-failed"})
	for _, stale := range []updateAttempt{older, previous} {
		if _, err := stale.markShown(dir); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(dir, "companion-update.log")
	backup := older.path(dir) + ".backup"
	for _, path := range []string{log, backup} {
		if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := filepath.Join(dir, updateResultPrefix+"folder.json")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	current := startResultAttempt(t, dir, "0.99.0", updateAppInstall, false)

	for _, path := range []string{older.path(dir), older.shownPath(dir), previous.path(dir), previous.shownPath(dir)} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stale %s: %v, want it removed", filepath.Base(path), err)
		}
	}
	for _, path := range []string{current.path(dir), filepath.Join(dir, updateAttemptFile), log, backup, folder} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s: %v, want it kept", filepath.Base(path), err)
		}
	}
	if got := readUpdateAttempt(dir); got != current {
		t.Errorf("current attempt = %+v, want %+v", got, current)
	}
}

func TestUpdateOutcomes_TheCompanionHandlesEveryDocumentedCodeAndNoOther(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, found := strings.Cut(string(readme), "| What happened | Outcome codes |")
	if !found {
		t.Fatal("README.md has no outcome code table")
	}
	documented := map[string]bool{}
	for line := range strings.Lines(strings.TrimLeft(table, "\r\n")) {
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) != 4 {
			break
		}
		for i, word := range strings.Split(cells[2], "`") {
			if i%2 == 1 {
				documented[word] = true
			}
		}
	}
	// The codes without a message of their own: two that are not failures, and the general failure.
	handled := map[string]bool{"running": true, "success": true, "failed": true}
	for code := range updateFailureReasons {
		handled[code] = true
	}
	for code := range updateConfirmationFailures {
		handled[code] = true
	}
	if !maps.Equal(handled, documented) {
		t.Errorf("the Companion handles %v, README.md lists %v", slices.Sorted(maps.Keys(handled)), slices.Sorted(maps.Keys(documented)))
	}
}
