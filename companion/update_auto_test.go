package main

import (
	"context"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const checkForUpdatesLabel = "Check for updates automatically"

func TestCheckForUpdates_OnByDefaultAndInBothMenusWhenTheCompanionCanUpdate(t *testing.T) {
	fakeTerminalCommand(t, `{"installed":"0.96.0","latest":"0.96.0","method":"homebrew","oneClick":true}`, "")
	s, _, _, menu := menuShell(t)

	if !s.preferences().CheckForUpdates {
		t.Error("checking for updates on its own is off by default")
	}
	item := menu.FindByLabel(checkForUpdatesLabel)
	if item == nil || !item.Checked() {
		t.Fatalf("menu = %q; want %q checked", menuLabels(menu), checkForUpdatesLabel)
	}
}

func TestCheckForUpdates_NoSwitchWithoutAnUpdateEntry(t *testing.T) {
	_, _, _, menu := menuShell(t)
	if menu.FindByLabel(checkForUpdatesLabel) != nil {
		t.Errorf("menu = %q; a companion that cannot update shows the switch", menuLabels(menu))
	}
}

func TestCheckForUpdates_TurnedOffSavesAndStopsOnlyTheAutomaticCheck(t *testing.T) {
	withVersion(t, "0.96.0")
	s, calls := bundledScript(t, `{"installed":"0.96.0","latest":"0.96.0","method":"binary","oneClick":true,"image":false}`)
	told := []preferences{}
	s.tellPreferences = func(p preferences) { told = append(told, p) }

	if err := s.changeCheckForUpdates(false); err != nil {
		t.Fatal(err)
	}
	saved, err := readSettings(s.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.checksForUpdates() || len(told) != 1 || told[0].CheckForUpdates {
		t.Errorf("saved %+v, told %+v; want it off in the file and both menus", saved, told)
	}

	s.appCommands.checkUpdates(t.Context())
	if raw, _ := os.ReadFile(calls); len(raw) != 0 {
		t.Errorf("the automatic check ran while off: %q", raw)
	}
	s.appCommands.busy.Lock()
	s.appCommands.check(t.Context(), true)
	s.appCommands.busy.Unlock()
	if raw, _ := os.ReadFile(calls); len(raw) == 0 {
		t.Error("a manual check did not ask the command")
	}
}

func TestCheckForUpdates_NativeSwitchRefreshesBothMenus(t *testing.T) {
	s, _, menu := updateShell(t, "", nil)
	var told []preferences
	s.tellPreferences = func(p preferences) { told = append(told, p) }
	checked := make(chan struct{})
	s.appCommands.latest = func(context.Context, bool) (release, error) {
		close(checked)
		return release{}, nil
	}
	item := menu.FindByLabel("Updates").GetSubmenu().FindByLabel(checkForUpdatesLabel)
	s.menuActions()[checkForUpdatesID](false)
	if item.Checked() || len(told) != 1 || told[0].CheckForUpdates {
		t.Errorf("native checked = %v, pages told %+v; want both off", item.Checked(), told)
	}
	if action := menu.FindByLabel("Updates").GetSubmenu().FindByLabel("Check for updates"); action == nil || !action.Enabled() {
		t.Error("manual check is unavailable with automatic checks off")
	}
	s.menuActions()[checkForUpdatesID](true)
	select {
	case <-checked:
	case <-time.After(time.Second):
		t.Fatal("automatic check did not start")
	}
	s.appCommands.busy.Lock()
	defer s.appCommands.busy.Unlock()
	if !item.Checked() || len(told) != 2 || !told[1].CheckForUpdates {
		t.Errorf("native checked = %v, pages told %+v; want both on", item.Checked(), told)
	}
}

func TestCheckForUpdates_NativeUpdateStillAsksForConfirmationWhileAutomaticChecksAreOff(t *testing.T) {
	s, _, menu := updateShell(t, "0.97.0", nil)
	s.appCommands.checkUpdates(t.Context())
	if err := s.changeCheckForUpdates(false); err != nil {
		t.Fatal(err)
	}
	asked := false
	s.appCommands.ask = func() { asked = true }
	s.menuActions()[updateID](false)
	if !asked {
		t.Error("native update did not ask for confirmation")
	}
	item := menu.FindByLabel("Updates").GetSubmenu().FindByLabel("Update to v0.97.0")
	if item == nil || !item.Enabled() {
		t.Error("known release is unavailable with automatic checks off")
	}
}

func TestOlderCLI_NotesASeparateCommandOlderThanTheApp(t *testing.T) {
	withVersion(t, "0.97.0")
	for _, tc := range []struct {
		name, other string
		older       bool
	}{
		{"older", "0.96.0", true},
		{"same", "0.97.0", false},
		{"newer", "0.98.0", false},
		{"not a release", "dev", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := bundledScript(t, `{"installed":"0.97.0","latest":"0.97.0","method":"binary","oneClick":true,"image":false}`)
			other := fakeSeparateCommand(t, filepath.Join(t.TempDir(), "my bin", binaryName), tc.other)

			s.appCommands.checkUpdates(t.Context())

			got := s.updateStatus().OlderCLI
			if !tc.older {
				if got != nil {
					t.Errorf("older CLI = %+v; want none", got)
				}
				return
			}
			want := olderCLI{Path: other, Version: "0.96.0", Command: fmt.Sprintf("'%s' upgrade", other)}
			if got == nil || *got != want {
				t.Errorf("older CLI = %+v; want %+v", got, want)
			}
		})
	}
}

func TestOlderCLI_NotedEvenWhenTheAutomaticCheckIsOff(t *testing.T) {
	withVersion(t, "0.97.0")
	s, _ := bundledScript(t, `{"installed":"0.97.0","latest":"0.97.0","method":"binary","oneClick":true,"image":false}`)
	fakeSeparateCommand(t, filepath.Join(t.TempDir(), binaryName), "0.96.0")
	off := false
	s.settings.CheckForUpdates = &off

	s.appCommands.checkUpdates(t.Context())

	if s.updateStatus().OlderCLI == nil {
		t.Error("no note about the older command while the automatic check is off")
	}
}

func TestOlderCLI_IgnoresAnAppsBundledCommandOnThePath(t *testing.T) {
	withVersion(t, "0.97.0")
	s, _ := bundledScript(t, `{"installed":"0.97.0","latest":"0.97.0","method":"binary","oneClick":true,"image":false}`)
	link := filepath.Join(t.TempDir(), binaryName)
	if err := os.WriteFile(s.appCommands.command, []byte("#!/bin/sh\necho 'agnostic-ai version 0.96.0'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.appCommands.command, link); err != nil {
		t.Fatal(err)
	}
	useSeparateCommand(t, link)

	s.appCommands.noteOlderCLI(context.Background())

	if got := s.appCommands.olderCLI; got != nil {
		t.Errorf("older CLI = %+v; want none for the app's own command", got)
	}

	another := filepath.Join(t.TempDir(), "Downloads", "Agnostic Companion.app", "Contents", "Resources", binaryName)
	fakeSeparateCommand(t, another, "0.96.0")
	s.appCommands.noteOlderCLI(context.Background())
	if got := s.appCommands.olderCLI; got != nil {
		t.Errorf("older CLI = %+v; want none for another copy of the app", got)
	}
}

func fakeSeparateCommand(t *testing.T, path, reports string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(fmt.Sprintf("#!/bin/sh\necho 'agnostic-ai version %s'\n", reports)), 0o700); err != nil {
		t.Fatal(err)
	}
	useSeparateCommand(t, path)
	return path
}

func useSeparateCommand(t *testing.T, path string) {
	t.Helper()
	previous := separateCommands
	t.Cleanup(func() { separateCommands = previous })
	separateCommands = func() iter.Seq[string] { return slices.Values([]string{path}) }
}

func TestInstallCommand_LeavesTheOneFromHomebrewAlone(t *testing.T) {
	s, calls := bundledScript(t, "")
	var said string
	s.appCommands.inform = func(_, message string) { said = message }
	homebrew := t.TempDir()
	other := fakeSeparateCommand(t, filepath.Join(homebrew, binaryName), "0.96.0")
	separateCommands = standaloneCandidates
	previousFolders := usualSystemFolders
	t.Cleanup(func() { usualSystemFolders = previousFolders })
	usualSystemFolders = []string{homebrew}
	// What an app opened from Finder gets.
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	s.appCommands.installCommand()

	if want := "agnostic-ai is already installed at " + other + ". Keep updating it the way you installed it."; said != want {
		t.Errorf("said %q; want %q", said, want)
	}
	if raw, _ := os.ReadFile(calls); len(raw) != 0 {
		t.Errorf("the app linked its own command beside it: %q", raw)
	}
}

func TestInstallCommand_SaysWhatTheCommandAnswered(t *testing.T) {
	s, _ := bundledScript(t, "")
	useSeparateCommand(t, filepath.Join(t.TempDir(), "none"))
	var said string
	s.appCommands.inform = func(_, message string) { said = message }
	for _, tc := range []struct{ script, want string }{
		{"echo 'Move the app first' >&2; exit 1", "Could not install the command line tool: Move the app first"},
		{"exit 1", "Could not install the command line tool: exit status 1"},
	} {
		if err := os.WriteFile(s.appCommands.command, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}

		s.appCommands.installCommand()

		if said != tc.want {
			t.Errorf("said %q; want %q", said, tc.want)
		}
	}
}

func TestInstallCommand_LinksWhenOnlyAnAppSuppliesTheCommand(t *testing.T) {
	s, calls := bundledScript(t, "Installed the command")
	var said string
	s.appCommands.inform = func(_, message string) { said = message }
	link := filepath.Join(t.TempDir(), binaryName)
	if err := os.Symlink(s.appCommands.command, link); err != nil {
		t.Fatal(err)
	}
	useSeparateCommand(t, link)

	s.appCommands.installCommand()

	raw, _ := os.ReadFile(calls)
	if want := "companion install-command --app " + s.appCommands.app + "\n"; string(raw) != want || said != "Installed the command" {
		t.Errorf("ran %q and said %q; want %q and its answer", raw, said, want)
	}
}

func TestOlderCLI_FindsStandaloneCommandBehindTheAppLink(t *testing.T) {
	withVersion(t, "0.97.0")
	dir := t.TempDir()
	s, _ := bundledScript(t, `{"installed":"0.97.0","latest":"0.97.0","image":false}`)
	link := filepath.Join(dir, binaryName)
	if err := os.Symlink(s.appCommands.command, link); err != nil {
		t.Fatal(err)
	}
	fallback := fakeSeparateCommand(t, filepath.Join(t.TempDir(), "shell's bin", binaryName), "0.96.0")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+filepath.Dir(fallback))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(config, "agnostic-ai", commandPathFile)
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(link), 0o600); err != nil {
		t.Fatal(err)
	}
	separateCommands = standaloneCandidates
	previousFolders := usualSystemFolders
	t.Cleanup(func() { usualSystemFolders = previousFolders })
	usualSystemFolders = nil
	if found, err := separateBinary(); err != nil || found != link {
		t.Errorf("normal command = %q, %v; want the recorded link", found, err)
	}

	s.appCommands.noteOlderCLI(t.Context())

	if got := s.appCommands.olderCLI; got == nil || got.Path != fallback || got.Command != shellQuote(fallback)+" upgrade" {
		t.Errorf("older CLI = %+v; want the quoted standalone path %q", got, fallback)
	}
}

// The monotonic clock behind Go's timers stops while a Mac sleeps, so the
// automatic check counts wall-clock time between ticks.
func TestWatchUpdates_ChecksOnceADayOfWallClockTimeAlsoAcrossSleep(t *testing.T) {
	s, _, _ := updateShell(t, "", nil)
	checks := 0
	s.appCommands.latest = func(context.Context, bool) (release, error) {
		checks++
		return release{}, nil
	}
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	ticks, clock := make(chan time.Time), make(chan time.Time)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.appCommands.watchUpdatesOn(ctx, ticks, func() time.Time { return <-clock })
	}()
	clock <- start
	tickAt := func(at time.Time) {
		// A second tick at the same time is taken only once the first one's
		// check ended, and is never due.
		for range 2 {
			ticks <- at
			clock <- at
		}
	}

	for _, step := range []struct {
		at   time.Duration
		want int
	}{
		{time.Hour, 1},
		{23*time.Hour + 59*time.Minute, 1},
		{30 * time.Hour, 2},
		{31 * time.Hour, 2},
		{53 * time.Hour, 2},
		{54 * time.Hour, 3},
		{-time.Hour, 4},
	} {
		tickAt(start.Add(step.at))
		if checks != step.want {
			t.Errorf("at %v, %d checks; want %d", step.at, checks, step.want)
		}
	}
	cancel()
	<-done
}

// An automatic check holds the busy lock while the status stays idle, so
// the native entries stay enabled and must say why they did nothing.
func TestNativeMenu_SaysAnUpdateCheckRunsWhileBusy(t *testing.T) {
	s, _, _ := updateShell(t, "", nil)
	var told []string
	s.appCommands.inform = func(title, message string) { told = append(told, title+": "+message) }
	s.appCommands.busy.Lock()
	defer s.appCommands.busy.Unlock()

	s.menuActions()[updateID](false)
	s.appCommands.installCommand()

	want := []string{"Check for updates: " + busyNotice, "Command line tool: " + busyNotice}
	if !slices.Equal(told, want) {
		t.Errorf("told %q; want %q", told, want)
	}
}
