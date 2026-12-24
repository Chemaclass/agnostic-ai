// Agnostic Companion: a small circle that floats over every app and
// counts the AI conversations that need the person, with a searchable
// list beside it that opens each one where it lives. It is a window on
// `agnostic-ai serve`: the server reads, opens and marks the
// conversations, and the companion asks it.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// version is the agnostic-ai release this companion was built for, set
// by `agnostic-ai companion install`; empty in a build made by hand.
var version string

// devBuild names a build that is no published release, such as
// dev-4804ee2, set by `agnostic-ai companion install`.
var devBuild string

// What `agnostic-ai companion` and its subcommands start the companion
// with, as its first argument.
const (
	// askVersion prints the release this companion was built for.
	askVersion = "--version"
	// askQuit ends the companion that runs.
	askQuit = "--quit"
	// askLoginOff takes the companion out of what starts at login.
	askLoginOff = "--disable-start-at-login"
	// askLoginOn puts the companion in what starts at login. An install
	// uses it to keep start at login on when the program moves.
	askLoginOn     = "--enable-start-at-login"
	askLoginStatus = "--start-at-login-status"
)

// notRunningExit is how a companion started with askQuit ends when no
// other companion runs. One that runs is told to quit, and the asking
// one then ends with 0.
const notRunningExit = 3

// asked returns which of those a companion was started with; empty for
// a plain start. args are the program's own, its path first.
func asked(args []string) string {
	if len(args) < 2 {
		return ""
	}
	// Earlier companions exit from --version even with the extra argument.
	if len(args) == 3 && args[1] == askVersion && args[2] == askLoginStatus {
		return askLoginStatus
	}
	switch args[1] {
	case askVersion, askQuit, askLoginOff, askLoginOn:
		return args[1]
	}
	return ""
}

//go:embed frontend
var embedded embed.FS

const (
	// panelWidth and panelHeight are the list window: the card and room
	// for its shadow.
	panelWidth  = 432
	panelHeight = 624
)

const appName = "Agnostic Companion"

// instanceID names the companion to the system, so a second start finds the first.
const instanceID = "dev.agnostic-ai.companion"

// Events the pages listen for.
const (
	// eventInbox says the latest list changed; pages read it again.
	eventInbox = "inbox"
	// eventPanelShown says the panel opened; its data is the corner nearest the bubble.
	eventPanelShown = "panel-shown"
	// eventPanelHidden says the panel closed, so it can leave its search until it opens again.
	eventPanelHidden = "panel-hidden"
	// eventAppearance says how the pages look changed; its data is the new appearance.
	eventAppearance = "appearance"
	// eventPreferences says the shortcut or the login setting changed; its data is the new preferences.
	eventPreferences = "preferences"
	// eventSettingsShown opens settings, with a refusal reason when a native switch failed.
	eventSettingsShown = "settings-shown"
	// eventSendSettingsShown says the panel opened on the send shortcut's setting; its data is the corner nearest the bubble.
	eventSendSettingsShown = "send-settings-shown"
	// eventQuitAsked says the panel opened on the question whether to quit; its data is the corner nearest the bubble.
	eventQuitAsked = "quit-asked"
	// eventSendShown says the send shortcut opened the panel; its data is the corner nearest the bubble.
	eventSendShown = "send-shown"
	// eventUpdate says the update entry changed; its data is the new update status.
	eventUpdate = "update"
	// eventUpdateAsked says the panel opened on the question whether to update; its data is the corner nearest the bubble.
	eventUpdateAsked = "update-asked"
	// eventKeptShells says the kept shells changed; its data is the new list.
	eventKeptShells = "kept-shells"
	// eventSpoken gives the page in front a sentence for the screen reader; its data is spoken.
	eventSpoken = "spoken"
)

// reopenGuard is how soon after the panel hid on losing focus a click
// on the bubble counts as that same dismissal. On systems where the
// click itself takes the focus, the panel hides first and the click
// arrives after; without the guard it would open again.
const reopenGuard = 250 * time.Millisecond

// keysGuard is how long a list that just opened may wait for the keys. An X11
// window manager can take them from the circle some milliseconds before it
// gives them to the list, so neither has them for a moment.
const keysGuard = 300 * time.Millisecond

// savePause is how long the bubble must rest before its place is saved.
const savePause = 500 * time.Millisecond

// shell owns the two windows.
type shell struct {
	app         *application.App
	bubble      application.Window
	panel       application.Window
	inbox       *inbox
	server      *server
	appCommands *appCommands

	settingsPath  string
	bubblePressed func() bool
	// insidePanel, when set, tells whether a window inside the list is in front.
	insidePanel func() bool
	// claimKeys, when set, lets the list take the keys as it shows.
	claimKeys func()
	// showQuietly, when set, shows the circle and leaves the keys with the app
	// in front. It is false when it cannot.
	showQuietly func() bool

	// screens lists the displays.
	screens func() []*application.Screen
	// shortcuts takes and gives back the keys that open the list from anywhere.
	shortcuts shortcuts
	// changingShortcut runs one shortcut change at a time, so two changes
	// cannot both pass the check that the shortcuts differ. Take it before mu.
	changingShortcut sync.Mutex
	// writingState keeps two writes of the state file from sharing its temp file.
	writingState sync.Mutex
	// login is the system's start at login setting.
	login           autostart
	tell            func(appearance)
	tellPreferences func(preferences)
	tellUpdate      func(updateStatus)
	tellKeptShells  func([]keptShell)
	// processStarts maps each of pids that runs to its start time, as
	// keptShell.ProcStart names it; nil reads the system's process table.
	processStarts func(pids []int) (map[int]string, error)
	// openPage opens a web page in the default browser.
	openPage func(string) error
	// sayAloud has the system read a sentence, and reports whether it can;
	// nil leaves it to the page in front.
	sayAloud func(string) bool
	// dashboardOpener replaces the browser when the dashboard's address is
	// ready; the live end-to-end harness sets it, the app leaves it nil.
	dashboardOpener func(view *exec.Cmd, target string) error
	end             func()
	endOnce         sync.Once
	// lastStart closes once the latest second start is answered. mu guards it.
	lastStart chan struct{}
	// placing keeps presence changes and opening the list from
	// interleaving their window changes. It guards hiddenAt and
	// waitingSeen. Take it before mu, never while holding mu.
	placing sync.Mutex
	// hiddenAt is where the circle was when it was hidden.
	hiddenAt point
	// putAt is where the circle was put when it was shown, at shownAt.
	putAt   point
	shownAt time.Time
	// waitingSeen is what waited in the last list read; known is false
	// until one was read.
	waitingSeen      waiting
	waitingSeenKnown bool
	// native holds the right-click menu's items by their id in menu.json.
	// nativeMu keeps two refreshes from interleaving.
	native   map[string]*application.MenuItem
	nativeMu sync.Mutex
	// labels are the menu.json labels by id, before refreshNative adds
	// keys or the way back. nativeMu guards it too.
	labels map[string]string

	// mu guards the fields below. A change to the settings holds it
	// through the write to disk, so two changes never write at once and
	// an older snapshot never lands after a newer one.
	mu sync.Mutex
	// settings is what is saved; every write saves all of it.
	settings settings
	// keptWake reads the list again when the next kept shell is due.
	keptWake *time.Timer
	// shortcutProblem says why the shortcut is not active; empty when it is.
	shortcutProblem string
	// sendShortcutProblem says the same for the send shortcut.
	sendShortcutProblem string
	// hiddenByFocusAt is when the panel last hid because it lost focus.
	hiddenByFocusAt time.Time
	// openedForKeysAt is when the list last opened to take the keys. It is
	// guarded by placing.
	openedForKeysAt time.Time
	// shortcutsHeld counts the shortcuts held down, where no window gets the
	// keys before they are up.
	shortcutsHeld atomic.Int32
	// panelAsked is whether the panel was last asked to show. A window
	// asked to hide still reads as visible for a moment.
	panelAsked bool
	save       *time.Timer
	// quitting is set once the companion quits: no place save starts then.
	quitting bool
	// startPlace is where the start put the bubble, until the person moves it.
	startPlace *point
	// presence is how the companion sits on the screen; the zero value is shown.
	presence presence
	// resized is where the last size change put the circle and the
	// halves its list keeps; nil once the circle moved anywhere else.
	resized *resizedPlace
}

// resizedPlace is a circle a size change placed, with the halves it sat
// in before the change. The move events the window system reports for
// the resize keep the list on that side.
type resizedPlace struct {
	bubble rect
	sits   halves
}

// presenceNow is the companion's presence, shown before any change.
func (s *shell) presenceNow() presence {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presenceLocked()
}

func (s *shell) presenceLocked() presence {
	if s.presence == "" {
		return shown
	}
	return s.presence
}

// hide takes the circle and the list off the screen, until the shortcut
// or a second start brings them back, or something new waits.
func (s *shell) hide() {
	s.setPresence(hidden)
}

// setPresence puts the windows where to says and tells the pages. It
// reports whether the presence changed.
func (s *shell) setPresence(to presence) bool {
	return s.changePresence("", to)
}

// changePresence is setPresence, only while the presence is from; an
// empty from means any.
func (s *shell) changePresence(from, to presence) bool {
	s.placing.Lock()
	defer s.placing.Unlock()
	return s.changePresenceLocked(from, to)
}

// changePresenceLocked is changePresence for a caller holding placing.
func (s *shell) changePresenceLocked(from, to presence) bool {
	s.mu.Lock()
	was := s.presenceLocked()
	if was == to || (from != "" && was != from) {
		s.mu.Unlock()
		return false
	}
	s.presence = to
	looks := s.settings.appearance()
	looks.Presence = to
	s.mu.Unlock()
	s.tell(looks)
	switch {
	case to == hidden:
		s.hiddenAt = s.bubblePlace()
		s.hidePanelLocked()
		s.bubble.Hide()
	case was == hidden:
		s.showBubble()
		s.placeReturningBubble()
	}
	s.refreshNative()
	return true
}

// showBubble shows the circle without taking the keys, where the system lets it.
func (s *shell) showBubble() {
	if s.showQuietly != nil && s.showQuietly() {
		s.bubble.SetAlwaysOnTop(true)
		return
	}
	s.bubble.Show()
}

// placeReturningBubble puts a circle shown again where it was hidden.
// Some window systems place a window again when it shows; a place no
// screen shows any more, such as on a display unplugged meanwhile,
// gives way to the default one.
func (s *shell) placeReturningBubble() {
	place := s.hiddenAt
	areas := s.workAreas()
	side := s.bubbleSide()
	if len(areas) > 0 && !onScreen(rect{X: place.X, Y: place.Y, Width: side, Height: side}, areas) {
		place.X, place.Y = defaultBubblePosition(areas[0], side)
	}
	s.putShownBubble(place)
}

// putShownBubble puts a circle that was just shown at place, and an open list
// beside it.
func (s *shell) putShownBubble(place point) {
	s.putAt, s.shownAt = place, time.Now()
	placeShown(s.bubble, place.X, place.Y)
	s.keepPanelBeside()
}

// placingTime is how long a window manager may take to put a shown circle in
// its place.
const placingTime = 300 * time.Millisecond

// bubbleSettling is true until a circle that was just shown is in its place.
// It reports others before, such as (0, 0).
func (s *shell) bubbleSettling() bool {
	return settlesLate && time.Since(s.shownAt) < placingTime
}

// bubblePlace is where the circle is, or where it was just sent.
func (s *shell) bubblePlace() point {
	if s.bubbleSettling() {
		return s.putAt
	}
	x, y := s.bubble.Position()
	return point{X: x, Y: y}
}

// bubbleOnScreen is the circle's place and the usable part of its screen. It
// is false when no screen is listed.
func (s *shell) bubbleOnScreen() (bubble, work rect, ok bool) {
	bubble = windowRect(s.bubble)
	if !s.bubbleSettling() {
		work, ok = s.workArea()
		return bubble, work, ok
	}
	bubble.X, bubble.Y = s.putAt.X, s.putAt.Y
	for _, area := range s.workAreas() {
		if onScreen(bubble, []rect{area}) {
			return bubble, area, true
		}
	}
	return bubble, rect{}, false
}

// settlesLate is true where a window manager can place a window, and give it
// the keys, some time after the companion shows it. Until then the window
// reports the place it had before.
var settlesLate = runtime.GOOS == "linux"

// placeShown puts a window that was just shown at x and y. A window manager
// keeps to a move that follows the showing, not to one that came before.
func placeShown(window application.Window, x, y int) {
	if atX, atY := window.Position(); settlesLate || atX != x || atY != y {
		window.SetPosition(x, y)
	}
}

// listRead notes what waits in a new list. While hidden, something new
// waiting brings the circle back faded, without the list or the keys. A
// screen reader hears what asks for an answer.
func (s *shell) listRead(list json.RawMessage) {
	now, ok := waitingIn(list, s.keptShells(), time.Now())
	if !ok {
		return
	}
	s.placing.Lock()
	before, known := s.waitingSeen, s.waitingSeenKnown
	s.waitingSeen, s.waitingSeenKnown = now, true
	s.placing.Unlock()
	if !known {
		return
	}
	if now.gained(before) {
		s.changePresence(hidden, fadedBack)
	}
	s.sayAsking(now.newlyAsking(before))
}

// quitRestWait is how long the companion waits for its server to stop
// before it ends. A server still starting holds it longer; it ends with
// this process anyway.
const quitRestWait = time.Second

// restBriefly stops the server, waiting for it at most quitRestWait.
func (s *shell) restBriefly() {
	rested := make(chan struct{})
	go func() {
		s.server.rest()
		close(rested)
	}()
	select {
	case <-rested:
	case <-time.After(quitRestWait):
	}
}

// quit stops the server, then ends the app once, however many ask. A
// place save still waiting is dropped: a closed window reports (0, 0).
func (s *shell) quit() {
	s.mu.Lock()
	s.quitting = true
	if s.save != nil {
		s.save.Stop()
	}
	s.mu.Unlock()
	s.restBriefly()
	// On macOS the app ends inside end, before Run returns.
	s.removeState()
	s.endOnce.Do(s.end)
}

// comeBack puts a hidden or faded companion back at full color.
func (s *shell) comeBack() {
	s.setPresence(shown)
}

// takeSecondStart answers starts in the order they came, away from the
// queue that brings them. It holds one, and on macOS and Windows the main
// thread fills it, so an answer that waits for that thread must not hold it up.
func (s *shell) takeSecondStart(second application.SecondInstanceData) {
	answered := make(chan struct{})
	s.mu.Lock()
	earlier := s.lastStart
	s.lastStart = answered
	s.mu.Unlock()
	go func() {
		defer close(answered)
		if earlier != nil {
			<-earlier
		}
		s.secondStart(second)
	}()
}

// secondStart answers a companion started while this one runs, which
// hands over its arguments and ends.
func (s *shell) secondStart(second application.SecondInstanceData) {
	switch asked(second.Args) {
	case askQuit:
		s.quit()
	case askLoginOff:
		// The companion that asked ended inside New and cannot do it.
		if err := s.changeStartAtLogin(false); err != nil {
			log.Print(err)
		}
	case askLoginOn:
		if err := s.changeStartAtLogin(true); err != nil {
			log.Print(err)
		}
	default:
		s.bringBack()
	}
}

// bringBack shows the companion at full color and opens its list.
func (s *shell) bringBack() {
	s.comeBackOpenedOn(eventPanelShown)
}

// comeBackOpenedOn puts the companion back at full color and opens the
// list on event, with no Hide in between.
func (s *shell) comeBackOpenedOn(event string) {
	s.comeBackOpenedWith(event, panelOpening{})
}

func (s *shell) comeBackOpenedWith(event string, opening panelOpening) {
	s.placing.Lock()
	defer s.placing.Unlock()
	s.changePresenceLocked("", shown)
	s.showPanelOpening(event, true, opening)
}

// showPanelToSend answers the send shortcut: the list opens to send the
// copied text, and stays open when it already was.
func (s *shell) showPanelToSend() {
	s.comeBackOpenedOn(eventSendShown)
}

// appReopened answers macOS reopening the running app, from Finder or
// `open`, like a second start. macOS counts no panel as a visible window, so
// Wails would show the hidden list itself, away from the circle.
func (s *shell) appReopened(cancel func()) {
	cancel()
	go s.bringBack()
}

// Panel events with a destination or a refusal carry it alongside the corner.
type panelOpening struct {
	From    string `json:"from"`
	Jump    bool   `json:"jump,omitempty"`
	Refusal string `json:"refusal,omitempty"`
}

// togglePanel answers a click on the bubble and the shortcut.
func (s *shell) togglePanel() { s.togglePanelOnWaiting(false) }

// togglePanelOnWaiting is togglePanel for a click on the circle; with
// jump, a panel it shows opens on the first waiting row.
func (s *shell) togglePanelOnWaiting(jump bool) {
	s.placing.Lock()
	defer s.placing.Unlock()
	if s.changePresenceLocked("", shown) {
		s.showPanelOpening(eventPanelShown, true, panelOpening{Jump: jump})
		return
	}
	s.mu.Lock()
	asked := s.panelAsked
	s.mu.Unlock()
	if asked && s.panel.IsVisible() {
		s.hidePanelLocked()
		return
	}
	s.mu.Lock()
	justDismissed := time.Since(s.hiddenByFocusAt) < reopenGuard
	s.mu.Unlock()
	if justDismissed {
		return
	}
	s.showPanelOpening(eventPanelShown, true, panelOpening{Jump: jump})
}

// showPanelWhileShown opens the list unless the companion is hidden or faded.
func (s *shell) showPanelWhileShown() {
	s.placing.Lock()
	defer s.placing.Unlock()
	if s.presenceNow() == shown {
		s.showPanelOn(eventPanelShown)
	}
}

// peeksQuietly is true where showing the panel leaves the keys where
// they are: on macOS it is a non-activating panel. Elsewhere a shown
// window may take them, so the page's note waits for the next showing.
var peeksQuietly = runtime.GOOS == "darwin"

// peekPanel shows the list beside the bubble, as showPanelWhileShown
// does, without taking the keys: the page asks after an open it left a
// note for, and the terminal it brought forward keeps them. It reports
// whether the panel showed.
func (s *shell) peekPanel() bool {
	s.placing.Lock()
	defer s.placing.Unlock()
	if !peeksQuietly || s.presenceNow() != shown {
		return false
	}
	s.showPanelFocused(eventPanelShown, false)
	return true
}

// showPanelOn opens the panel beside the bubble and tells it with event,
// whose data is the corner nearest the bubble. The caller holds placing,
// so a Hide cannot land between the presence it checked and the show.
func (s *shell) showPanelOn(event string) {
	s.showPanelFocused(event, true)
}

// showPanelFocused is showPanelOn, with the keys only when focus is true.
func (s *shell) showPanelFocused(event string, focus bool) {
	s.showPanelOpening(event, focus, panelOpening{})
}

func (s *shell) showPanelOpening(event string, focus bool, opening panelOpening) {
	nearest := corner("")
	bubble, work, placed := s.bubbleOnScreen()
	var x, y int
	if placed {
		x, y, nearest = placePanel(bubble, work, panelWidth, panelHeight)
		s.panel.SetPosition(x, y)
	}
	s.mu.Lock()
	s.panelAsked = true
	s.mu.Unlock()
	if focus {
		s.openedForKeysAt = time.Now()
		if s.claimKeys != nil {
			s.claimKeys()
		}
	}
	s.panel.Show()
	if placed {
		placeShown(s.panel, x, y)
	}
	if focus {
		s.panel.Focus()
	}
	if opening.Jump || opening.Refusal != "" {
		opening.From = string(nearest)
		s.panel.EmitEvent(event, opening)
		return
	}
	s.panel.EmitEvent(event, string(nearest))
}

func windowRect(w application.Window) rect {
	x, y := w.Position()
	width, height := w.Size()
	return rect{X: x, Y: y, Width: width, Height: height}
}

// workArea is the usable part of the screen the bubble is on, or of the
// primary screen when the bubble's screen is unknown. It is false when
// no screen is listed.
func (s *shell) workArea() (rect, bool) {
	screen, err := s.bubble.GetScreen()
	if err == nil && screen != nil {
		return rect{X: screen.WorkArea.X, Y: screen.WorkArea.Y, Width: screen.WorkArea.Width, Height: screen.WorkArea.Height}, true
	}
	areas := s.workAreas()
	if len(areas) == 0 {
		return rect{}, false
	}
	return areas[0], true
}

// screensWait is how long the companion waits at start for Wails to list
// the screens. Wails lists them in its own start handler, which runs
// beside the companion's.
const screensWait = 2 * time.Second

// workAreas waits for the screens and returns the usable part of each,
// the primary screen first. It is empty when none was listed in time.
func (s *shell) workAreas() []rect {
	deadline := time.Now().Add(screensWait)
	for len(s.screens()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	var primary, others []rect
	for _, screen := range s.screens() {
		work := rect{X: screen.WorkArea.X, Y: screen.WorkArea.Y, Width: screen.WorkArea.Width, Height: screen.WorkArea.Height}
		if screen.IsPrimary {
			primary = append(primary, work)
		} else {
			others = append(others, work)
		}
	}
	return append(primary, others...)
}

// placeBubble puts the bubble where the person left it, when a screen
// still shows that place, otherwise at the lower right of the first
// screen. With no screen listed it leaves the bubble where the system
// opened it. It follows the bubble's moves from then on, not earlier:
// Wails centers each new window and reports that as a move too.
func (s *shell) placeBubble(saved *point) {
	if position := s.startupBubblePosition(saved); position != nil {
		s.bubble.SetPosition(position.X, position.Y)
	}
	// Read back: a scaled screen can round the place.
	x, y := s.bubble.Position()
	s.mu.Lock()
	s.startPlace = &point{X: x, Y: y}
	s.mu.Unlock()
	s.bubble.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { s.bubbleMoved() })
}

// showStartupBubble places a bubble that started hidden, then shows it
// unless the person hid the companion meanwhile. It then comes back at
// that place, not where it was before the start placed it.
func (s *shell) showStartupBubble(saved *point) {
	s.placing.Lock()
	defer s.placing.Unlock()
	s.placeBubble(saved)
	s.keepPanelBeside()
	if s.presenceNow() == hidden {
		x, y := s.bubble.Position()
		s.hiddenAt = point{X: x, Y: y}
		return
	}
	if !s.bubble.IsVisible() {
		s.bubble.Show()
	}
}

func (s *shell) startupBubblePosition(saved *point) *point {
	workAreas := s.workAreas()
	if len(workAreas) == 0 {
		log.Print("no screen was listed in time; the bubble stays where the system opened it")
		return nil
	}
	side := s.bubbleSide()
	if saved != nil && onScreen(rect{X: saved.X, Y: saved.Y, Width: side, Height: side}, workAreas) {
		return saved
	}
	x, y := defaultBubblePosition(workAreas[0], side)
	return &point{X: x, Y: y}
}

// bubbleSide is the bubble window's side for the saved circle size.
func (s *shell) bubbleSide() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.bubbleSide()
}

// fitBubble sizes the bubble window to the saved circle size, keeping the
// screen edges it sits nearest, and keeps an open list beside it.
func (s *shell) fitBubble() {
	if s.bubble == nil {
		return
	}
	s.placing.Lock()
	defer s.placing.Unlock()
	side := s.bubbleSide()
	before := windowRect(s.bubble)
	if before.Width == side && before.Height == side {
		return
	}
	work, ok := s.workArea()
	if !ok {
		s.bubble.SetSize(side, side)
		return
	}
	x, y := resizedBubble(before, work, side)
	s.bubble.SetSize(side, side)
	s.bubble.SetPosition(x, y)
	// The window system may report no move for a resize, so the place is saved here.
	if err := s.changeSettings(func(saved *settings) { saved.Bubble = &point{X: x, Y: y} }); err != nil {
		log.Print(err)
	}
	// The halves come from before the resize: near the middle, the new
	// size alone would move the list to the other side.
	placed := resizedPlace{bubble: rect{X: x, Y: y, Width: side, Height: side}, sits: halvesOf(before, work)}
	s.mu.Lock()
	s.resized = &placed
	s.mu.Unlock()
	if s.panel.IsVisible() {
		panelX, panelY, _ := placePanelOn(placed.sits, placed.bubble, work, panelWidth, panelHeight)
		s.panel.SetPosition(panelX, panelY)
	}
}

// panelHalves is the halves an open list keeps beside the circle: the
// ones a size change kept while the circle stays where it put it,
// otherwise the ones the circle sits in now.
func (s *shell) panelHalves(bubble, work rect) halves {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resized != nil && s.resized.bubble == bubble {
		return s.resized.sits
	}
	s.resized = nil
	return halvesOf(bubble, work)
}

// keepPanelBeside moves an open panel beside the bubble without reopening it
// or moving keyboard focus.
func (s *shell) keepPanelBeside() {
	if !s.panel.IsVisible() {
		return
	}
	if bubble, work, ok := s.bubbleOnScreen(); ok {
		x, y, _ := placePanelOn(s.panelHalves(bubble, work), bubble, work, panelWidth, panelHeight)
		s.panel.SetPosition(x, y)
	}
}

// bubbleMoved keeps an open panel beside the bubble, and saves the bubble's
// new place once it rests, unless the start put it there.
func (s *shell) bubbleMoved() {
	s.keepPanelBeside()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.save != nil {
		s.save.Stop()
	}
	if s.quitting {
		return
	}
	s.save = time.AfterFunc(savePause, func() {
		x, y := s.bubble.Position()
		place := point{X: x, Y: y}
		s.mu.Lock()
		keep := s.quitting || s.startPlace != nil && *s.startPlace == place
		if !keep {
			s.startPlace = nil
		}
		s.mu.Unlock()
		if keep {
			return
		}
		if err := s.changeSettings(func(saved *settings) { saved.Bubble = &place }); err != nil {
			log.Print(err)
		}
	})
}

// changeSettings applies change to the settings and saves them, as one
// step: the lock is held from the change through the write. A failed
// write keeps the settings as they were.
func (s *shell) changeSettings(change func(saved *settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.settings
	change(&s.settings)
	err := saveSettingsChange(s.settingsPath, before, change)
	if err != nil {
		s.settings = before
	}
	return err
}

// Clicking the bubble to drag it must not dismiss its open panel.
func (s *shell) panelLostFocus() {
	s.placing.Lock()
	defer s.placing.Unlock()
	if !s.panel.IsVisible() || s.panel.IsFocused() || (s.insidePanel != nil && s.insidePanel()) {
		return
	}
	s.mu.Lock()
	asked := s.panelAsked
	s.mu.Unlock()
	// Outside macOS, hiding the panel can hand the keys to the bubble. Focusing
	// the panel then would show it again.
	if !asked {
		s.putPanelAway()
		return
	}
	if s.bubble.IsFocused() || (s.bubblePressed != nil && s.bubblePressed()) {
		s.panel.Focus()
		return
	}
	if s.keysReachPanel() {
		return
	}
	s.hidePanelLocked()
	s.mu.Lock()
	s.hiddenByFocusAt = time.Now()
	s.mu.Unlock()
}

// keysReachPanel waits for the keys of a list that just opened, and tells
// whether they came.
func (s *shell) keysReachPanel() bool {
	if !settlesLate {
		return false
	}
	for due := s.openedForKeysAt; time.Since(due) < keysGuard; {
		if s.panel.IsFocused() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
		if s.shortcutsHeld.Load() > 0 {
			due = time.Now()
		}
	}
	return false
}

// hidePanel hides the list because the page or the person asked.
func (s *shell) hidePanel() {
	s.placing.Lock()
	defer s.placing.Unlock()
	s.hidePanelLocked()
}

// hidePanelLocked is hidePanel for a caller holding placing.
func (s *shell) hidePanelLocked() {
	s.mu.Lock()
	s.panelAsked = false
	s.mu.Unlock()
	s.putPanelAway()
}

func (s *shell) putPanelAway() {
	s.panel.Hide()
	s.panel.EmitEvent(eventPanelHidden)
}

// routes serves the companion's pages and the few calls they make.
func (s *shell) routes(in *inbox, pages fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/inbox", in.list)
	mux.HandleFunc("POST /api/open", in.pass(serverOpenPath))
	mux.HandleFunc("GET /api/open/late", in.lateOpen)
	mux.HandleFunc("POST /api/open/late/dismiss", in.dismissLateOpen)
	mux.HandleFunc("POST /api/mark", in.pass(serverMarkPath))
	mux.HandleFunc("POST /api/rename", in.pass(serverRenamePath))
	mux.HandleFunc("POST /api/delete", in.pass(serverDeletePath))
	mux.HandleFunc("POST /api/stop-shell", in.pass(serverStopShellPath))
	mux.HandleFunc("POST /api/stop-session", in.pass(serverStopSessionPath))
	mux.HandleFunc("POST /api/approvals/ask", in.pass(serverApprovalsAskPath))
	mux.HandleFunc("POST "+serverApprovalsDecidePath, in.pass(serverApprovalsDecidePath))
	mux.HandleFunc("GET /api/settings", in.readSettings)
	mux.HandleFunc("POST "+serverSettingsPath, in.pass(serverSettingsPath))
	mux.HandleFunc("POST "+serverSettingsSyncPath, in.pass(serverSettingsSyncPath))
	mux.HandleFunc("GET /api/clipboard", in.clipboard)
	mux.HandleFunc("POST /api/send", in.send)
	mux.HandleFunc("POST /api/prompt", in.pass(serverPromptPath))
	mux.HandleFunc("POST "+serverMailboxSendPath, in.pass(serverMailboxSendPath))
	mux.HandleFunc("GET "+serverMailboxThreadsPath, in.readMailbox(serverMailboxThreadsPath))
	mux.HandleFunc("POST "+serverMailboxThreadPath, in.pass(serverMailboxThreadPath))
	mux.HandleFunc("POST "+serverMailboxStagePath, in.pass(serverMailboxStagePath))
	mux.HandleFunc("POST "+serverMailboxRefsPath, in.pass(serverMailboxRefsPath))
	mux.HandleFunc("GET "+serverMailboxClaimsPath, in.readMailbox(serverMailboxClaimsPath))
	mux.HandleFunc("POST "+serverMailboxClaimPath, in.pass(serverMailboxClaimPath))
	mux.HandleFunc("POST "+serverMailboxReleasePath, in.pass(serverMailboxReleasePath))
	mux.HandleFunc("POST "+serverMailboxDismissPath, in.pass(serverMailboxDismissPath))
	mux.HandleFunc("POST "+serverMailboxHandoffPath, in.pass(serverMailboxHandoffPath))
	mux.HandleFunc("POST "+serverMailboxApprovePath, in.pass(serverMailboxApprovePath))
	mux.HandleFunc("POST "+serverMailboxQueuePath, in.pass(serverMailboxQueuePath))
	mux.HandleFunc("GET "+serverMailboxSettingsPath, in.readMailbox(serverMailboxSettingsPath))
	mux.HandleFunc("POST "+serverMailboxSettingsPath, in.pass(serverMailboxSettingsPath))
	mux.HandleFunc("POST /api/panel/toggle", func(w http.ResponseWriter, r *http.Request) {
		// The circle sends {"jump": true} while a row waits; the shortcut sends nothing.
		var asked struct {
			Jump bool `json:"jump"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes)).Decode(&asked); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "toggle {jump?}"})
			return
		}
		s.togglePanelOnWaiting(asked.Jump)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/panel/hide", func(w http.ResponseWriter, _ *http.Request) {
		s.hidePanel()
		w.WriteHeader(http.StatusNoContent)
	})
	// Unlike toggle, show skips the reopen guard: the page hid the panel itself.
	// The page asks after an open fails, which can come long after a hide;
	// only the shortcut or a second start brings it back.
	mux.HandleFunc("POST /api/panel/show", func(w http.ResponseWriter, _ *http.Request) {
		s.showPanelWhileShown()
		w.WriteHeader(http.StatusNoContent)
	})
	// The page waits for no panel-shown when the answer says none showed.
	mux.HandleFunc("POST /api/panel/peek", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"shown": s.peekPanel()})
	})
	mux.HandleFunc("GET /api/preferences", s.getPreferences)
	mux.HandleFunc("POST /api/preferences/shortcut", s.setShortcut(s.changeOpenShortcut))
	mux.HandleFunc("POST /api/preferences/send-shortcut", s.setShortcut(s.changeSendShortcut))
	mux.HandleFunc("POST /api/preferences/start-at-login", s.setPreferenceSwitch(s.changeStartAtLogin))
	mux.HandleFunc("POST /api/preferences/check-for-updates", s.setPreferenceSwitch(s.changeCheckForUpdates))
	mux.HandleFunc("GET /api/appearance", s.getAppearance)
	mux.HandleFunc("POST /api/appearance/animate", s.setAppearanceSwitch(s.setAnimate))
	mux.HandleFunc("POST /api/appearance/dim-when-idle", s.setAppearanceSwitch(s.setDimWhenIdle))
	mux.HandleFunc("POST /api/appearance/small-companion", s.setAppearanceSwitch(s.setSmallCompanion))
	mux.HandleFunc("GET /api/kept-shells", s.getKeptShells)
	mux.HandleFunc("POST /api/kept-shells/keep", s.keepShell)
	mux.HandleFunc("POST /api/kept-shells/forget", s.forgetShells)
	mux.HandleFunc("GET /api/update", s.getUpdate)
	mux.HandleFunc("POST /api/update", s.checkNow)
	mux.HandleFunc("POST /api/update/start", s.startUpdate)
	mux.HandleFunc("POST /api/update/release-page", s.openReleasePage)
	mux.HandleFunc("POST /api/dashboard", s.dashboard)
	mux.HandleFunc("POST /api/docs", s.openDocsPage)
	mux.HandleFunc("POST /api/hide", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		s.hide()
	})
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		s.quit()
	})
	mux.Handle("/", application.BundledAssetFileServer(pages))
	return mux
}

// floating makes a window a frameless, see-through panel that stays
// above other apps, on every desktop, without taking over the menu bar
// or the taskbar.
func floating(options application.WebviewWindowOptions) application.WebviewWindowOptions {
	options.Frameless = true
	options.AlwaysOnTop = true
	options.DisableResize = true
	options.BackgroundType = application.BackgroundTypeTransparent
	options.BackgroundColour = application.NewRGBA(0, 0, 0, 0)
	options.DefaultContextMenuDisabled = true
	options.Mac = application.MacWindow{
		Backdrop:      application.MacBackdropTransparent,
		DisableShadow: true,
		CornerType:    application.MacWindowCornerTypeSquare,
		WindowClass:   application.MacWindowClassPanel,
		PanelPreferences: application.MacPanelPreferences{
			NonActivating:          true,
			BecomesKeyOnlyIfNeeded: true,
		},
		WindowLevel: application.MacWindowLevelFloating,
		CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
			application.MacWindowCollectionBehaviorFullScreenAuxiliary,
		// Named for links, but without it Tab skips every button unless
		// System Settings > Keyboard > Keyboard navigation is on.
		WebviewPreferences: application.MacWebviewPreferences{TabFocusesLinks: application.Enabled},
	}
	options.Windows = application.WindowsWindow{
		HiddenOnTaskbar:                   true,
		DisableFramelessWindowDecorations: true,
		BackdropType:                      application.None,
	}
	return options
}

func (s *shell) createWindows(saved settings) {
	if err := s.bubbleMenu(); err != nil {
		log.Fatal(err)
	}
	s.bubble = inPoints(s.app.Window.NewWithOptions(floating(application.WebviewWindowOptions{
		Name:   "bubble",
		Title:  appName,
		Width:  saved.bubbleSide(),
		Height: saved.bubbleSide(),
		Hidden: bubbleStartsHidden,
		// The bubble is index.html: Wails serves pages only from a folder that has one.
		URL: "/",
	})))
	s.prepareStartupBubble(saved.Bubble)
	s.panel = inPoints(s.app.Window.NewWithOptions(floating(application.WebviewWindowOptions{
		Name:   "panel",
		Title:  appName + " conversations",
		Width:  panelWidth,
		Height: panelHeight,
		URL:    s.appCommands.panelPage(),
		Hidden: true,
		// The page handles Escape: it first closes its menu or a rename.
	})))

	keepTabInPage(s.bubble)
	keepTabInPage(s.panel)
	s.bubblePressed = func() bool { return mousePressedOver(s.bubble.NativeWindow()) }
	s.claimKeys = func() { claimKeys(s.panel.NativeWindow()) }
	s.showQuietly = func() bool { return showQuietly(s.bubble.NativeWindow()) }

	s.bubble.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) { s.panelLostFocus() })
	s.panel.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) { s.panelLostFocus() })

	s.app.Event.RegisterApplicationEventHook(events.Mac.ApplicationShouldHandleReopen, func(event *application.ApplicationEvent) {
		s.appReopened(event.Cancel)
	})
}

func main() {
	ask := asked(os.Args)
	switch ask {
	case askVersion:
		fmt.Println(version)
		return
	case askLoginStatus:
		app := application.New(application.Options{Name: appName})
		enabled, err := systemAutostart(app.Autostart).IsEnabled()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(enabled)
		return
	}
	path, err := settingsPath()
	if err != nil {
		log.Fatal(err)
	}
	// An unreadable file moves aside only once this is the one companion
	// that runs, below; a second launch leaves it where it is.
	saved, err := readSettings(path)
	_, unreadable := errors.AsType[*unreadableSettings](err)
	// A companion asked to quit or to change the login needs no settings,
	// and must answer even when the file cannot be read.
	if err != nil && !unreadable && ask == "" {
		log.Fatal(err)
	}
	pages, err := fs.Sub(embedded, "frontend")
	if err != nil {
		log.Fatal(err)
	}

	takeFirstClick()
	preferX11()
	s := &shell{settingsPath: path, settings: saved, server: newServer(), sayAloud: sayAloud}
	s.inbox = newInbox(s.server, version, func() {
		s.app.Event.Emit(eventInbox, s.inbox.version())
		s.listRead(s.inbox.held())
	})
	s.tell = func(looks appearance) {
		s.app.Event.Emit(eventAppearance, looks)
	}
	in := s.inbox
	// Lock before dispatch because a GTK clipboard read can run a nested event loop.
	var clipboard sync.Mutex
	in.readClipboard = func() string {
		clipboard.Lock()
		defer clipboard.Unlock()
		return application.InvokeSyncWithResult(func() string {
			text, _ := s.app.Clipboard.Text()
			return text
		})
	}
	in.readClipboardHTML = clipboardHTML
	in.answered = s.sayAnswered
	in.writeClipboard = func(ctx context.Context, text string) bool {
		clipboard.Lock()
		defer clipboard.Unlock()
		return application.InvokeSyncWithResult(func() bool {
			return ctx.Err() == nil && s.app.Clipboard.SetText(text)
		})
	}
	s.app = application.New(application.Options{
		Name:        appName,
		Description: "The AI conversations that need you, floating over every app.",
		Mac: application.MacOptions{
			// No Dock icon and no menu bar of its own.
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
		// Existing Sway rules match this ID.
		Linux:   application.LinuxOptions{ApplicationID: linuxAppID},
		Windows: application.WindowsOptions{WebviewUserDataPath: webviewDataPath(path)},
		Assets:  application.AssetOptions{Handler: s.routes(in, pages)},
		// One companion at a time. Starting it again brings back the one
		// that runs and opens its list, instead of a second circle.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               instanceID,
			OnSecondInstanceLaunch: s.takeSecondStart,
		},
	})
	s.end = s.app.Quit
	// A companion started while another runs hands over its arguments and
	// ends inside New, so from here on this is the only one.
	switch ask {
	case askQuit:
		os.Exit(notRunningExit)
	case askLoginOff, askLoginOn:
		login := systemAutostart(s.app.Autostart)
		change := login.Disable
		if ask == askLoginOn {
			change = login.Enable
		}
		if err := change(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if unreadable {
		if saved, err = loadSettings(path); err != nil {
			log.Fatal(err)
		}
		s.settings = saved
	}

	s.screens = func() []*application.Screen { return listScreens(s.app) }
	s.shortcuts = s.systemShortcuts()
	s.login = systemAutostart(s.app.Autostart)
	s.tellPreferences = func(prefs preferences) {
		s.app.Event.Emit(eventPreferences, prefs)
	}
	s.tellUpdate = func(status updateStatus) {
		s.app.Event.Emit(eventUpdate, status)
	}
	s.tellKeptShells = func(kept []keptShell) {
		s.app.Event.Emit(eventKeptShells, kept)
	}
	s.openPage = s.app.Browser.OpenURL
	s.createWindows(saved)
	updateContext, stopUpdates := context.WithCancel(context.Background())
	defer stopUpdates()
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		seeThrough()
		if !bubbleStartsHidden {
			s.placeBubble(saved.Bubble)
		}
		s.registerShortcuts()
		in.start()
		s.armKeptWake()
		go s.watchEndedKeeps(updateContext)
		go s.appCommands.watchUpdates(updateContext)
		go s.watchSettings(updateContext)
	})

	err = s.app.Run()
	s.removeState()
	// The server also stops by itself when this process ends; this stops it sooner.
	s.restBriefly()
	if err != nil {
		stopUpdates()
		log.Fatal(err) //nolint:gocritic // stopUpdates runs on the line above; the deferred call covers the normal return
	}
}
