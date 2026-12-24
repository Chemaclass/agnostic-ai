package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/chemaclass/agnostic-ai/companion/internal/atomicfile"
)

const (
	updateResultEnv       = "AGNOSTIC_AI_COMPANION_UPDATE_RESULT"
	updateAttemptFile     = "companion-update-current.json"
	updateResultPrefix    = "companion-update-result-"
	updateRecordLimit     = 4096
	updateAppInstall      = "app"
	updateTerminalInstall = "terminal"
)

type updateAttempt struct {
	File        string `json:"file"`
	Version     string `json:"version"`
	Install     string `json:"install"`
	TargetedNPM bool   `json:"targetedNpm,omitempty"`
}

type updateResult struct {
	Version string `json:"version"`
	Install string `json:"install"`
	Step    string `json:"step"`
	Outcome string `json:"outcome"`
}

func updateInstall(terminal bool) string {
	if terminal {
		return updateTerminalInstall
	}
	return updateAppInstall
}

func newUpdateAttempt(dir, next, install string, targetedNPM bool) (updateAttempt, error) {
	// Listed before this attempt's file exists, so the sweep cannot take it.
	stale := updateResultFiles(dir)
	file, err := os.CreateTemp(dir, updateResultPrefix+"*.json")
	if err != nil {
		return updateAttempt{}, err
	}
	attempt := updateAttempt{File: filepath.Base(file.Name()), Version: next, Install: install, TargetedNPM: targetedNPM}
	if err := file.Close(); err != nil {
		_ = os.Remove(file.Name())
		return updateAttempt{}, err
	}
	if err := attempt.save(dir); err != nil {
		_ = os.Remove(file.Name())
		return updateAttempt{}, err
	}
	// An updater from an earlier attempt can write its result late, so
	// more than the previous attempt's files can be left.
	for _, path := range stale {
		_ = os.Remove(path)
	}
	return attempt, nil
}

func updateResultFiles(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var paths []string
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".shown")
		if entry.Type().IsRegular() && (updateAttempt{File: name}).named() {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths
}

func readUpdateAttempt(dir string) updateAttempt {
	data, err := readUpdateRecord(filepath.Join(dir, updateAttemptFile))
	if err != nil {
		return updateAttempt{}
	}
	var attempt updateAttempt
	if json.Unmarshal(data, &attempt) != nil || !attempt.valid() {
		return updateAttempt{}
	}
	return attempt
}

func (a updateAttempt) named() bool {
	return a.File == filepath.Base(a.File) && strings.HasPrefix(a.File, updateResultPrefix) && strings.HasSuffix(a.File, ".json")
}

func (a updateAttempt) valid() bool {
	if !a.named() {
		return false
	}
	_, stable := stableReleaseVersion(a.Version)
	return stable && !strings.HasPrefix(a.Version, "v") && (a.Install == updateAppInstall || a.Install == updateTerminalInstall)
}

func (a updateAttempt) path(dir string) string {
	return filepath.Join(dir, a.File)
}

func (a updateAttempt) save(dir string) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return atomicfile.Replace(filepath.Join(dir, updateAttemptFile), append(data, '\n'))
}

func (a updateAttempt) logMarker() string {
	return "Companion update attempt: " + a.File
}

func (a updateAttempt) ownsLog(path string) bool {
	file, err := atomicfile.OpenShared(path)
	if err != nil {
		return true
	}
	defer func() { _ = file.Close() }()
	header, err := io.ReadAll(io.LimitReader(file, 512))
	if err != nil || len(header) == 0 {
		return true
	}
	return strings.Contains("\n"+string(header), "\n"+a.logMarker()+"\n")
}

func (a updateAttempt) shownPath(dir string) string {
	return a.path(dir) + ".shown"
}

func (a updateAttempt) shown(dir string) bool {
	_, err := os.Stat(a.shownPath(dir))
	return err == nil
}

func (a updateAttempt) markShown(dir string) (bool, error) {
	file, err := os.OpenFile(a.shownPath(dir), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	switch {
	case errors.Is(err, os.ErrExist):
		return false, nil
	case err != nil:
		return false, err
	default:
		return true, file.Close()
	}
}

func readUpdateRecord(path string) ([]byte, error) {
	file, err := atomicfile.OpenShared(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, updateRecordLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > updateRecordLimit {
		return nil, fmt.Errorf("%s: update record exceeds %d bytes: %w", path, updateRecordLimit, fs.ErrInvalid)
	}
	return data, nil
}

// result is empty until the updater writes a record for this attempt.
func (a updateAttempt) result(dir string) updateResult {
	data, err := readUpdateRecord(a.path(dir))
	if err != nil {
		return updateResult{}
	}
	var result updateResult
	if json.Unmarshal(data, &result) != nil || result.Version != a.Version || result.Install != a.Install {
		return updateResult{}
	}
	return result
}

// The outcome codes are listed in README.md; a test keeps both in step.
var updateConfirmationFailures = map[string]string{
	"release-changed":     "The release changed. Check for updates again.",
	"release-unconfirmed": "Could not confirm the release. Check for updates again.",
}

var updateFailureReasons = map[string]string{
	"update-running":                      errUpdateRunning.Error(),
	"app-location-unwritable":             "the app is not in a folder that can be updated. Move it to Applications, open it from there, then update",
	"app-needs-administrator":             "this account cannot change the app in Applications. An administrator has to install the new version from the release page",
	"download-failed":                     "the release could not be downloaded. Check your connection",
	"checksum-list-invalid":               "the release's checksum list could not be read",
	"checksum-mismatch":                   "the download did not match its checksum",
	"provenance-invalid":                  "the download's build provenance did not verify",
	"signature-invalid":                   "the downloaded app failed its signature check",
	"installed-signer-unpinned":           "the app that runs is not signed by this project. Download the new disk image by hand once",
	"signer-mismatch":                     "the download is not signed by this project",
	"version-mismatch":                    "the download is not the version it should be",
	"replacement-kept":                    "the new app could not replace the earlier one, which was kept",
	"restore-failed":                      "the earlier companion could not be restored. See the log for its saved location",
	"updated-app-start-failed":            "the updated companion could not restart",
	"updated-app-restored":                "the updated companion could not start, so the earlier one was restored",
	"earlier-app-start-failed":            "the earlier companion could not restart. Open it again",
	"install-failed":                      "the companion could not finish installing the update",
	"package-not-published":               "the package manager does not serve the new version yet. Try again later",
	"package-manager-unavailable":         "the package manager could not run from the companion",
	"npm-not-started":                     "the package manager could not run from the companion",
	"cli-upgraded-companion-failed":       "the CLI was upgraded, but the companion update failed",
	"cli-upgraded-companion-start-failed": "the CLI was upgraded, but the companion could not restart",
	"current-cli-companion-start-failed":  "the companion could not restart",
}

func (r updateResult) confirmationFailure() string {
	if r.Install != updateTerminalInstall {
		return ""
	}
	return updateConfirmationFailures[r.Outcome]
}

func (r updateResult) failed() bool {
	return r.Outcome != "" && r.Outcome != "running" && r.Outcome != "success"
}

func (r updateResult) reason() string {
	if reason, known := updateFailureReasons[r.Outcome]; known {
		return reason
	}
	return "the update command failed"
}

func (r updateResult) failedAfterRestart(next string, terminal bool) bool {
	switch r.Outcome {
	case "", "success":
		return false
	case "running":
		// The updater reached the restart, yet the earlier version runs:
		// it failed, even if it could not record how.
		return r.Step == updateRestarting && newerRelease(next, version)
	}
	if terminal {
		return true
	}
	if r.Step != updateRestarting {
		return false
	}
	if newerRelease(next, version) {
		return true
	}
	switch r.Outcome {
	case "updated-app-start-failed", "updated-app-restored", "restore-failed", "earlier-app-start-failed":
		return true
	}
	return false
}

func failedUpdateAfterRestart(path string, terminal bool) updateStatus {
	dir := filepath.Dir(path)
	attempt := readUpdateAttempt(dir)
	idle := updateStatus{State: updateIdle}
	if !attempt.valid() || attempt.Install != updateInstall(terminal) || newerRelease(version, attempt.Version) || attempt.shown(dir) {
		return idle
	}
	result := attempt.result(dir)
	if !result.failedAfterRestart(attempt.Version, terminal) {
		return idle
	}
	// A log without this attempt's marker belongs to a later update by an older companion.
	if !attempt.ownsLog(path) {
		return idle
	}
	marked, err := attempt.markShown(dir)
	if err != nil {
		log.Print(err)
	}
	if err != nil || !marked {
		return idle
	}
	if reason := result.confirmationFailure(); reason != "" {
		return updateStatus{State: updateIdle, Result: updateReleaseChanged, Reason: reason, Log: path}
	}
	status := updateStatus{State: updateFailed, Version: attempt.Version, Reason: result.reason(), Log: path, Manual: attempt.TargetedNPM}
	if terminal && !attempt.TargetedNPM {
		status.Command = upgradeCommand
	}
	return status
}

var errUpdateRunning = errors.New("another update is running. Wait for it to finish")

// openUpdateLog starts a new log and locks it. The updater inherits the
// lock with the log and holds it until it ends, also when the companion
// quits meanwhile, so none starts beside it.
func openUpdateLog(path string) (*os.File, error) {
	if earlier, err := os.Open(path); err == nil {
		err := tryLockFile(earlier)
		_ = earlier.Close()
		if lockHeldElsewhere(err) {
			return nil, errUpdateRunning
		}
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".companion-update-log-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	if err := temp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil, err
	}
	// A lock on Windows also keeps the updater from writing.
	if runtime.GOOS != "windows" {
		if err := tryLockFile(file); err != nil {
			log.Print(err)
		}
	}
	return file, nil
}
