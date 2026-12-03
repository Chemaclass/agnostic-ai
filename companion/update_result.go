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
	file, err := os.CreateTemp(dir, updateResultPrefix+"*.json")
	if err != nil {
		return updateAttempt{}, err
	}
	attempt := updateAttempt{File: filepath.Base(file.Name()), Version: next, Install: install, TargetedNPM: targetedNPM}
	if err := file.Close(); err != nil {
		_ = os.Remove(file.Name())
		return updateAttempt{}, err
	}
	previous, _ := readUpdateAttempt(dir)
	if err := attempt.save(dir); err != nil {
		_ = os.Remove(file.Name())
		return updateAttempt{}, err
	}
	if previous.File != "" {
		_ = os.Remove(previous.path(dir))
		_ = os.Remove(previous.shownPath(dir))
	}
	return attempt, nil
}

func readUpdateAttempt(dir string) (attempt updateAttempt, exists bool) {
	data, err := readUpdateRecord(filepath.Join(dir, updateAttemptFile))
	if err != nil {
		return updateAttempt{}, !errors.Is(err, os.ErrNotExist)
	}
	if json.Unmarshal(data, &attempt) != nil || !attempt.valid() {
		return updateAttempt{}, true
	}
	return attempt, true
}

func (a updateAttempt) valid() bool {
	if a.File != filepath.Base(a.File) || !strings.HasPrefix(a.File, updateResultPrefix) || !strings.HasSuffix(a.File, ".json") {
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

func (a updateAttempt) result(dir string) (updateResult, bool) {
	data, err := readUpdateRecord(a.path(dir))
	if err != nil {
		return updateResult{}, true
	}
	// An older updater leaves the result file empty.
	if len(data) == 0 {
		return updateResult{}, false
	}
	var result updateResult
	if json.Unmarshal(data, &result) != nil || result.Version != a.Version || result.Install != a.Install {
		return updateResult{}, true
	}
	return result, true
}

func (r updateResult) confirmationFailure() string {
	if r.Install == updateTerminalInstall {
		switch r.Outcome {
		case "release-changed":
			return "The release changed. Check for updates again."
		case "release-unconfirmed":
			return "Could not confirm the release. Check for updates again."
		}
	}
	return ""
}

func (r updateResult) failed() bool {
	return r.Outcome != "" && r.Outcome != "running" && r.Outcome != "success"
}

func (r updateResult) reason() string {
	switch r.Outcome {
	case "app-location-unwritable":
		return "the app is not in a folder that can be updated. Move it to Applications, open it from there, then update"
	case "download-failed":
		return "the release could not be downloaded. Check your connection"
	case "checksum-list-invalid":
		return "the release's checksum list could not be read"
	case "checksum-mismatch":
		return "the download did not match its checksum"
	case "provenance-invalid":
		return "the download's build provenance did not verify"
	case "signature-invalid":
		return "the downloaded app failed its signature check"
	case "installed-signer-unpinned":
		return "the app that runs is not signed by this project. Download the new disk image by hand once"
	case "signer-mismatch":
		return "the download is not signed by this project"
	case "version-mismatch":
		return "the download is not the version it should be"
	case "replacement-kept":
		return "the new app could not replace the earlier one, which was kept"
	case "restore-failed":
		return "the earlier companion could not be restored. See the log for its saved location"
	case "updated-app-start-failed":
		return "the updated companion could not restart"
	case "updated-app-restored":
		return "the updated companion could not start, so the earlier one was restored"
	case "earlier-app-start-failed":
		return "the earlier companion could not restart. Open it again"
	case "install-failed":
		return "the companion could not finish installing the update"
	case "package-not-published":
		return "the package manager does not serve the new version yet. Try again later"
	case "package-manager-unavailable", "npm-not-started":
		return "the package manager could not run from the companion"
	case "cli-upgraded-companion-failed":
		return "the CLI was upgraded, but the companion update failed"
	case "cli-upgraded-companion-start-failed":
		return "the CLI was upgraded, but the companion could not restart"
	case "current-cli-companion-start-failed":
		return "the companion could not restart"
	default:
		return "the update command failed"
	}
}

func (r updateResult) failedAfterRestart(next string, terminal bool) bool {
	if r.Outcome == "" || r.Outcome == "success" {
		return false
	}
	if terminal {
		return r.Outcome != "running"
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
	attempt, exists := readUpdateAttempt(dir)
	if !exists || attempt.valid() && !attempt.ownsLog(path) {
		return legacyFailedUpdateAfterRestart(path, terminal)
	}
	idle := updateStatus{State: updateIdle}
	if attempt.Install != updateInstall(terminal) || newerRelease(version, attempt.Version) || attempt.shown(dir) {
		return idle
	}
	result, structured := attempt.result(dir)
	if !structured {
		return legacyFailedUpdateAfterRestart(path, terminal)
	}
	if !result.failedAfterRestart(attempt.Version, terminal) {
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

// Each updater keeps its own log descriptor across a retry.
func openUpdateLog(path string) (*os.File, error) {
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
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
}
