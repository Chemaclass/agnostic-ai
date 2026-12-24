package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var companionExecutable = os.Executable

func bundledCommand(executable string) (app, command string, ok bool) {
	executable, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", "", false
	}
	contents := filepath.Dir(filepath.Dir(executable))
	app = filepath.Dir(contents)
	if filepath.Base(filepath.Dir(executable)) != "MacOS" || filepath.Base(contents) != "Contents" || filepath.Ext(app) != ".app" {
		return "", "", false
	}
	command = filepath.Join(contents, "Resources", binaryName)
	info, err := os.Stat(command)
	return app, command, err == nil && info.Mode().IsRegular()
}

func ownBundledCommand() (app, command string, ok bool) {
	executable, err := companionExecutable()
	if err != nil {
		return "", "", false
	}
	return bundledCommand(executable)
}

func stableReleaseVersion(named string) ([3]uint64, bool) {
	var version [3]uint64
	parts := strings.Split(strings.TrimPrefix(named, "v"), ".")
	if len(parts) != len(version) {
		return version, false
	}
	for i, part := range parts {
		if part == "" || len(part) > 1 && part[0] == '0' {
			return version, false
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return version, false
			}
		}
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return version, false
		}
		version[i] = number
	}
	return version, true
}

func newerRelease(next, current string) bool {
	newer, ok := stableReleaseVersion(next)
	installed, known := stableReleaseVersion(current)
	return ok && known && slices.Compare(newer[:], installed[:]) > 0
}

// The states of the update entry both menus show.
const (
	updateUnavailable = "unavailable"
	updateIdle        = "idle"
	updateChecking    = "checking"
	updateAvailable   = "available"
	updateUpdating    = "updating"
	updateFailed      = "failed"
)

// updateID is the update entry in menu.json.
const updateID = "update"

// checkForUpdatesID is the switch for the check the companion makes on its own.
const checkForUpdatesID = "checkForUpdates"

const (
	updateDownloading = "downloading"
	updateVerifying   = "verifying"
	updateRestarting  = "restarting"
)

// What a check someone asked for found, when it found no release to offer.
const (
	updateLatest         = "latest"
	updateUnreachable    = "unreachable"
	updateReleaseChanged = "release-changed"
	updateCommandMissing = "command-missing"
)

// updateStatus is what the update entry shows; Version names the newer release.
type updateStatus struct {
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
	// Current is the version that runs.
	Current string `json:"current,omitempty"`
	// DevBuild names the running build when it is no published release.
	DevBuild string `json:"devBuild,omitempty"`
	Step     string `json:"step,omitempty"`
	Result   string `json:"result,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Log      string `json:"log,omitempty"`
	Manual   bool   `json:"manual,omitempty"`
	// Command is the terminal fallback for a manual update or a failed automatic update.
	Command      string `json:"command,omitempty"`
	CommandShell string `json:"commandShell,omitempty"`
	// Terminal says the companion was installed from the terminal.
	Terminal bool `json:"terminal,omitempty"`
	// OlderCLI is a separate agnostic-ai command older than the disk image app.
	OlderCLI *olderCLI `json:"olderCLI,omitempty"`
}

// olderCLI is an agnostic-ai command installed apart from the disk image
// app, such as with Homebrew, that is older than the app. Command upgrades
// it the way it was installed; the companion never runs it.
type olderCLI struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Command string `json:"command"`
}

// upgradeCommand updates a terminal install, the CLI and the companion together.
const upgradeCommand = "agnostic-ai upgrade"

// legacyNPMCommand comes from CLIs that did not identify the npm prefix.
const legacyNPMCommand = "npm install -g agnostic-ai@latest"

// release is a newer release to offer.
type release struct {
	Version      string
	Manual       bool
	Command      string
	CommandShell string
}

// terminalCommand finds the agnostic-ai command of a companion installed
// from the terminal.
var terminalCommand = findBinary

// separateCommands lists candidates for a standalone CLI.
var separateCommands = standaloneCandidates

// terminalOneClick says agnostic-ai upgrade can replace and restart the companion here.
var terminalOneClick = runtime.GOOS == "darwin"

// updateLabel names the update entry in its state; model.js updateLabelOf says the same in the list.
func updateLabel(base string, status updateStatus) string {
	switch status.State {
	case updateChecking:
		return "Checking for updates…"
	case updateAvailable, updateFailed:
		if status.offersUpdate() {
			return "Update to v" + status.Version
		}
	case updateUpdating:
		return "Updating to v" + status.Version + "…"
	}
	return base
}

func (status updateStatus) offersUpdate() bool {
	return status.State == updateAvailable || status.State == updateFailed && !status.Manual
}

func (status updateStatus) busy() bool {
	return status.State == updateChecking || status.State == updateUpdating
}

// appCommands updates the companion. app is the disk image app holding
// command; a companion installed from the terminal has no app and runs
// agnostic-ai upgrade with its command instead.
type appCommands struct {
	shell        *shell
	app, command string
	busy         sync.Mutex
	latest       func(ctx context.Context, refresh bool) (release, error)
	inform       func(title, message string)
	// ask opens the list on the question whether to update.
	ask func()

	mu       sync.Mutex
	current  updateStatus
	olderCLI *olderCLI
}

// packaged says this is the disk image app, which `agnostic-ai companion` does not start.
func (c *appCommands) packaged() bool { return c != nil && c.app != "" }

func (c *appCommands) panelPage() string {
	if c.packaged() {
		return "/panel.html?packaged"
	}
	return "/panel.html"
}

func (s *shell) ownAppCommands() *appCommands {
	controls := &appCommands{shell: s, current: updateStatus{State: updateIdle}}
	if app, command, ok := ownBundledCommand(); ok {
		controls.app, controls.command = app, command
		controls.latest = func(ctx context.Context, refresh bool) (release, error) {
			return cliRelease(ctx, command, version, refresh, true)
		}
	} else if command, err := terminalCommand(); err == nil {
		controls.command = command
		controls.latest = func(ctx context.Context, refresh bool) (release, error) {
			return cliRelease(ctx, command, version, refresh, false)
		}
	} else {
		return nil
	}
	controls.current = failedUpdateAfterRestart(controls.logPath(), controls.app == "")
	controls.inform = func(title, message string) {
		dialog := s.app.Dialog.Info().SetTitle(title).SetMessage(message)
		dialog.AddButton("OK").SetAsDefault()
		dialog.Show()
	}
	controls.ask = func() { s.comeBackOpenedOn(eventUpdateAsked) }
	return controls
}

// cliRelease asks command for the latest stable release; the CLI keeps
// its answer for a day unless refresh is set. The disk image app offers a
// release only when it has a disk image for this Mac. A terminal install can
// update and restart on macOS when the selected CLI supports it.
func cliRelease(ctx context.Context, command, current string, refresh, app bool) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"companion", "update-status", "--json"}
	if refresh {
		args = append(args, "--refresh")
	}
	ask := exec.CommandContext(ctx, command, args...)
	if app {
		ask.Env = append(os.Environ(), "AGNOSTIC_AI_COMPANION_KEEP_IMAGE_OFFER=1")
	} else {
		ask.Env = append(os.Environ(), "AGNOSTIC_AI_COMPANION_SKIP_IMAGE=1")
	}
	withoutConsoleWindow(ask)
	out, err := ask.Output()
	if err != nil {
		return release{}, fmt.Errorf("check for companion updates: %w", err)
	}
	var status struct {
		Installed       string `json:"installed"`
		Latest          string `json:"latest"`
		Method          string `json:"method"`
		Command         string `json:"command"`
		OneClick        bool   `json:"oneClick"`
		ConfirmsRelease bool   `json:"confirmsRelease"`
		Image           bool   `json:"image"`
		ImageError      string `json:"imageError"`
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return release{}, fmt.Errorf("check for companion updates: %w", err)
	}
	if !newerRelease(status.Latest, current) || !app && newerRelease(status.Installed, status.Latest) {
		return release{}, nil
	}
	next := release{Version: strings.TrimPrefix(status.Latest, "v")}
	if app {
		if status.ImageError != "" {
			return release{}, fmt.Errorf("check for companion updates: %s", status.ImageError)
		}
		if !status.Image {
			return release{}, nil
		}
		return next, nil
	}
	_, stable := stableReleaseVersion(status.Installed)
	next.Manual = !stable || !status.OneClick || !status.ConfirmsRelease || !terminalOneClick
	switch {
	case status.Method == "npm" && status.Command != legacyNPMCommand:
		next.Command = status.Command
		next.Manual = next.Manual || next.Command == ""
	case status.Method == "binary" && status.Command != "":
		next.Command = status.Command
	case next.Manual:
		next.Command = upgradeCommand
	}
	if next.Command != "" && next.Command != upgradeCommand && runtime.GOOS == "windows" {
		next.CommandShell = "PowerShell"
	}
	return next, nil
}

func (s *shell) updateStatus() updateStatus {
	status := updateStatus{State: updateUnavailable}
	if s.appCommands != nil {
		status = s.appCommands.status()
	}
	status.Current, status.DevBuild = version, devBuild
	return status
}

// runUpdate answers the update entry in the right-click menu: the list
// opens on the question when a release is known, and shows the check
// otherwise. After a failed update a newer release may be out, so it checks.
func (s *shell) runUpdate() {
	if s.appCommands == nil {
		return
	}
	switch s.appCommands.status().State {
	case updateAvailable:
		s.appCommands.ask()
	case updateIdle, updateFailed:
		if s.appCommands.begin(func() { s.appCommands.check(context.Background(), true) }) {
			s.comeBackOpenedOn(eventPanelShown)
		} else {
			s.appCommands.inform("Check for updates", busyNotice)
		}
	}
}

// releasesURL is the project's release page; only stable releases are offered.
const releasesURL = "https://github.com/Chemaclass/agnostic-ai/releases"

// openReleasePage answers the list's Release page: the known release, or the
// latest one, where the companion cannot update itself.
func (s *shell) openReleasePage(w http.ResponseWriter, _ *http.Request) {
	c := s.appCommands
	if c == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "this companion has no update entry; open " + releasesURL + "/latest"})
		return
	}
	page := releasesURL + "/latest"
	if named := c.status().Version; named != "" {
		if _, ok := stableReleaseVersion(named); ok {
			page = releasesURL + "/tag/v" + named
		}
	}
	if err := s.openPage(page); err != nil {
		writeJSON(w, http.StatusInternalServerError, apiError{Error: fmt.Sprintf("open %s: %v", page, err)})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *shell) getUpdate(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.updateStatus())
}

// checkNow answers the list's Check for updates.
func (s *shell) checkNow(w http.ResponseWriter, _ *http.Request) {
	c := s.appCommands
	if c == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "this companion cannot update itself; run agnostic-ai upgrade"})
		return
	}
	if !c.begin(func() { c.check(context.Background(), true) }) {
		writeJSON(w, http.StatusConflict, apiError{Error: "the companion is busy with an update or an install; try again in a moment"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// startUpdate answers the list's Update and restart, and Retry.
func (s *shell) startUpdate(w http.ResponseWriter, r *http.Request) {
	c := s.appCommands
	if c == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "this companion cannot update itself; run agnostic-ai upgrade"})
		return
	}
	if err := c.start(r.URL.Query().Get("version")); err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *appCommands) start(expected string) error {
	if !c.busy.TryLock() {
		return errors.New("the companion is busy with an update or an install; try again in a moment")
	}
	status := c.status()
	var err error
	switch {
	case status.State != updateAvailable && status.State != updateFailed:
		err = errors.New("no update is known; check for updates first")
	case expected != "" && status.Version != expected:
		err = errors.New("the offered release changed; check for updates again")
	case status.Manual && status.State == updateFailed:
		err = errors.New("check for updates again before retrying this update")
	case status.Manual && status.Command != "":
		shell := status.CommandShell
		if shell == "" {
			shell = "a terminal"
		}
		err = fmt.Errorf("update this install by running %s in %s", status.Command, shell)
	case status.Manual:
		err = errors.New("update agnostic-ai through the package manager you installed it with")
	}
	if err != nil {
		c.busy.Unlock()
		return err
	}
	go func() {
		defer c.busy.Unlock()
		c.update(status.Version)
	}()
	return nil
}
func (c *appCommands) status() updateStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current
}

// setStatus keeps status and tells the pages. What a check found is told
// once and not kept, so a later read does not say it again.
func (c *appCommands) setStatus(status updateStatus) {
	status.Current, status.DevBuild = version, devBuild
	status.Terminal = c.app == ""
	c.mu.Lock()
	status.OlderCLI = c.olderCLI
	kept := status
	kept.Result = ""
	c.current = kept
	c.mu.Unlock()
	c.shell.refreshNative()
	if c.shell.tellUpdate != nil {
		c.shell.tellUpdate(status)
	}
}

// busyNotice answers a native entry that found the busy lock held. The
// entries stay enabled while an automatic check or an install holds it.
const busyNotice = "An update check or an install is running. Try again in a moment."

// begin runs work in the background unless a check, an update or an install runs.
func (c *appCommands) begin(work func()) bool {
	if !c.busy.TryLock() {
		return false
	}
	go func() {
		defer c.busy.Unlock()
		work()
	}()
	return true
}

func (c *appCommands) installCommand() {
	if !c.busy.TryLock() {
		c.inform("Command line tool", busyNotice)
		return
	}
	defer c.busy.Unlock()
	// An app opened from Finder gets a short PATH, where install-command does not find another one.
	for path := range separateCommands() {
		if resolved, err := filepath.EvalSymlinks(path); err == nil && !suppliedByApp(resolved) {
			c.inform("Command line tool", "agnostic-ai is already installed at "+path+". Keep updating it the way you installed it.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, c.command, "companion", "install-command", "--app", c.app).CombinedOutput()
	message := strings.TrimSpace(string(out))
	if err != nil {
		message = "Could not install the command line tool: " + cmp.Or(message, err.Error())
	}
	c.inform("Command line tool", message)
}

func (c *appCommands) checkUpdates(ctx context.Context) {
	if !c.busy.TryLock() {
		return
	}
	defer c.busy.Unlock()
	if c.shell.autoUpdateCheck() {
		c.check(ctx, false)
		return
	}
	c.noteOlderCLI(ctx)
	c.setStatus(c.status())
}

func (s *shell) autoUpdateCheck() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.checksForUpdates()
}

// noteOlderCLI looks for a separate agnostic-ai command older than the
// disk image app; the caller holds busy.
func (c *appCommands) noteOlderCLI(ctx context.Context) {
	if c.app == "" {
		return
	}
	found := findOlderCLI(ctx)
	c.mu.Lock()
	c.olderCLI = found
	c.mu.Unlock()
}

func findOlderCLI(ctx context.Context) *olderCLI {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	seen := make(map[string]bool)
	for path := range separateCommands() {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || seen[resolved] {
			continue
		}
		seen[resolved] = true
		// A bundled command refuses upgrade and points to its app's menu.
		if suppliedByApp(resolved) {
			continue
		}
		ask := exec.CommandContext(ctx, path, "--version")
		withoutConsoleWindow(ask)
		out, err := ask.Output()
		if err != nil {
			continue
		}
		named, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "agnostic-ai version ")
		if _, stable := stableReleaseVersion(named); !ok || !stable {
			continue
		}
		if !newerRelease(version, named) {
			return nil
		}
		return &olderCLI{Path: path, Version: named, Command: shellQuote(path) + " upgrade"}
	}
	return nil
}

// suppliedByApp says a command, its links followed, is the one inside a disk image app.
func suppliedByApp(resolved string) bool {
	return strings.HasSuffix(filepath.Dir(resolved), filepath.Join(".app", "Contents", "Resources"))
}

// shellQuote writes path as one word for a POSIX shell.
func shellQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// neverStarted says a command could not run at all, such as one that was removed.
func neverStarted(err error) bool {
	var lookup *exec.Error
	var start *fs.PathError
	return errors.As(err, &lookup) || errors.As(err, &start)
}

// check looks for a newer release; the caller holds busy. Only a check
// someone asked for says what it found, and asks before updating.
func (c *appCommands) check(ctx context.Context, asked bool) {
	known := c.status()
	failed := known.State == updateFailed
	// A failure stays on screen while the companion looks on its own.
	if asked || !failed {
		c.setStatus(updateStatus{State: updateChecking, Version: known.Version})
	}
	c.noteOlderCLI(ctx)
	next, err := c.latest(ctx, asked)
	if ctx.Err() != nil {
		c.setStatus(known)
		return
	}
	if err != nil {
		if asked {
			known.Result = updateUnreachable
			if neverStarted(err) {
				known.Result = updateCommandMissing
			}
		} else {
			log.Print(err)
		}
		c.setStatus(known)
		return
	}
	// A manual failure tells the person to check again, for what can be done now.
	checksAgain := asked && known.Manual
	if failed && !checksAgain && !newerRelease(next.Version, known.Version) {
		c.setStatus(known)
		if asked {
			c.ask()
		}
		return
	}
	if next.Version == "" {
		found := updateStatus{State: updateIdle}
		if asked {
			found.Result = updateLatest
		}
		c.setStatus(found)
		return
	}
	c.setStatus(updateStatus{
		State: updateAvailable, Version: next.Version, Manual: next.Manual, Command: next.Command, CommandShell: next.CommandShell,
	})
	if asked {
		c.ask()
	}
}

func (c *appCommands) logPath() string {
	return filepath.Join(filepath.Dir(c.shell.settingsPath), "companion-update.log")
}

func (c *appCommands) update(next string) {
	path := c.logPath()
	dir := filepath.Dir(path)
	offered := c.status()
	fallback := offered.Command
	targetedNPM := c.app == "" && fallback != "" && fallback != upgradeCommand
	if c.app == "" && fallback == "" {
		fallback = upgradeCommand
	}
	// Terminal installs use the generic update message.
	step := ""
	if c.app != "" {
		step = updateDownloading
	}
	c.setStatus(updateStatus{State: updateUpdating, Version: next, Step: step})
	file, err := openUpdateLog(path)
	var attempt updateAttempt
	markShown := func() {
		if attempt.File != "" {
			if _, err := attempt.markShown(dir); err != nil {
				log.Print(err)
			}
		}
	}
	failed := func(reason string, checkAgain bool) {
		markShown()
		status := updateStatus{State: updateFailed, Version: next, Reason: reason, Log: path, Manual: checkAgain}
		if !checkAgain {
			status.Command, status.CommandShell = fallback, offered.CommandShell
		}
		c.setStatus(status)
	}
	releaseChanged := func(reason string) {
		markShown()
		c.setStatus(updateStatus{State: updateIdle, Result: updateReleaseChanged, Reason: reason, Log: path})
	}
	if errors.Is(err, errUpdateRunning) {
		failed(err.Error(), false)
		return
	}
	if err != nil {
		log.Print(err)
		failed("the update log could not be written", false)
		return
	}
	defer func() { _ = file.Close() }()
	attempt, err = newUpdateAttempt(dir, next, updateInstall(c.app == ""), targetedNPM)
	if err != nil {
		log.Print(err)
		failed("the update result could not be written", false)
		return
	}
	// The updater must survive the companion ending while it replaces the
	// app, so it writes to the log file and never to a pipe.
	command := exec.Command(c.command, "companion", "update-app", "--app", c.app, "--version", next)
	env := append(os.Environ(), updateResultEnv+"="+attempt.path(dir), "PATH="+packageManagerPath(os.Getenv("PATH")))
	if c.app == "" {
		command = exec.Command(c.command, "upgrade", "--companion-confirmed-release", next)
		env = append(env, "AGNOSTIC_AI_COMPANION_UPDATE=1")
	}
	if _, err := file.WriteString(attempt.logMarker() + "\n"); err != nil {
		log.Print(err)
		failed("the update log could not be written", false)
		return
	}
	command.Env = env
	detached(command)
	command.Stdout, command.Stderr = file, file
	if err := command.Start(); err != nil {
		log.Print(err)
		failed("the update command could not start", false)
		return
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			result := attempt.result(dir)
			if reason := result.confirmationFailure(); reason != "" {
				releaseChanged(reason)
				return
			}
			if err != nil || result.failed() {
				// A terminal updater that recorded nothing may have refused a
				// release that changed, so retrying the same offer cannot work.
				unrecorded := c.app == "" && result.Outcome == ""
				failed(result.reason(), unrecorded || targetedNPM && result.Outcome != "npm-not-started")
				return
			}
			// The updater restarts the companion; one still running here was left out.
			failed("the companion did not restart. Quit it and open it again", targetedNPM)
			return
		case <-ticker.C:
			if step == "" {
				continue
			}
			now := attempt.result(dir).Step
			if now != step && (now == updateDownloading || now == updateVerifying || now == updateRestarting) {
				step = now
				c.setStatus(updateStatus{State: updateUpdating, Version: next, Step: step})
			}
		}
	}
}

// packageManagerPath adds the folders package managers install into to
// path: an app started from the desktop gets a short PATH without them.
func packageManagerPath(path string) string {
	folders := filepath.SplitList(path)
	for _, folder := range usualBinaryFolders() {
		if !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}
	return strings.Join(folders, string(os.PathListSeparator))
}

// updateCheckEvery is wall-clock time. Go's timers run on a clock that
// stops while a Mac sleeps, so a daily timer would wait for a day awake.
const updateCheckEvery = 24 * time.Hour

func (c *appCommands) watchUpdates(ctx context.Context) {
	if c == nil {
		return
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	c.watchUpdatesOn(ctx, ticker.C, time.Now)
}

// watchUpdatesOn checks at once and then on the first tick a day after the
// last check. A clock set back counts as due.
func (c *appCommands) watchUpdatesOn(ctx context.Context, ticks <-chan time.Time, now func() time.Time) {
	last := now().Round(0)
	c.checkUpdates(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			at := now().Round(0)
			if since := at.Sub(last); since >= 0 && since < updateCheckEvery {
				continue
			}
			last = at
			c.checkUpdates(ctx)
		}
	}
}
