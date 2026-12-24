package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// fakeWindow counts what the shell asks of a window; anything else panics.
// mu lets a test watch a window the shell changes from another goroutine.
type fakeWindow struct {
	application.Window
	mu           sync.Mutex
	hides, shows int
	visible      bool
	focused      bool
	// x and y are where the window is; moves counts SetPosition calls.
	x, y  int
	moves int
	// showsAt, when set, is where the system puts the window when it shows again.
	showsAt *point
	// onShow, when set, hears where the window is as it shows.
	onShow func(at point)
	// moveListeners hear the moves the window system reports.
	moveListeners []func(*application.WindowEvent)
	// reportedMoves counts the moves the window system reports later.
	reportedMoves int
	// side is the window's width and height; zero is the regular bubble.
	side int
	// events are the names of the events the shell sent the window's page.
	events []string
	// eventData holds what each event carried, in the order of events.
	eventData [][]any
	// screenless makes GetScreen fail, as before Wails lists the screens.
	screenless bool
	// dropsHiddenMoves ignores a move while the window is off the screen,
	// as an X11 window does before the system first shows it.
	dropsHiddenMoves bool
	// managedAt, when set, is where a window manager puts the window once
	// it gets to it, unless a move followed the showing.
	managedAt *point
	// movedShown is true once the window was moved after it last showed.
	movedShown bool
	// reports, when set, is the place the window reports while its window
	// manager is still moving it.
	reports *point
	onTop   bool
}

func newFakeWindow() *fakeWindow {
	return &fakeWindow{visible: true, x: 1000, y: 700}
}

func (w *fakeWindow) Hide() application.Window {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hides++
	w.visible = false
	return w
}

func (w *fakeWindow) Show() application.Window {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.shows++
	w.visible = true
	w.movedShown = false
	if w.onShow != nil {
		w.onShow(point{X: w.x, Y: w.y})
	}
	if w.showsAt != nil {
		w.x, w.y = w.showsAt.X, w.showsAt.Y
		w.reportedMoves++
	}
	return w
}

func (w *fakeWindow) SetAlwaysOnTop(on bool) application.Window {
	w.onTop = on
	return w
}

func (w *fakeWindow) IsVisible() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.visible
}

func (w *fakeWindow) Focus() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.focused = true
}

func (w *fakeWindow) IsFocused() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.focused
}

func (w *fakeWindow) Position() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.reports != nil {
		return w.reports.X, w.reports.Y
	}
	return w.x, w.y
}

func (w *fakeWindow) Size() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.side == 0 {
		return bubbleSide, bubbleSide
	}
	return w.side, w.side
}

func (w *fakeWindow) SetSize(width, _ int) application.Window {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.side = width
	return w
}

func (w *fakeWindow) SetPosition(x, y int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.moves++
	w.reportedMoves++
	if w.dropsHiddenMoves && !w.visible {
		return
	}
	w.movedShown = w.visible
	w.x, w.y = x, y
}

// manage is the window manager getting to a window that showed.
func (w *fakeWindow) manage() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.movedShown {
		w.x, w.y = w.managedAt.X, w.managedAt.Y
	}
}

func (w *fakeWindow) OnWindowEvent(kind events.WindowEventType, listen func(*application.WindowEvent)) func() {
	if kind == events.Common.WindowDidMove {
		w.moveListeners = append(w.moveListeners, listen)
	}
	return func() {}
}

func (w *fakeWindow) EmitEvent(name string, data ...any) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, name)
	w.eventData = append(w.eventData, data)
	return true
}
func (w *fakeWindow) GetScreen() (*application.Screen, error) {
	if w.screenless {
		return nil, errors.New("no screen yet")
	}
	return &application.Screen{WorkArea: application.Rect{Width: 1440, Height: 900}}, nil
}

// placedShell is a shell with stand-in windows, the list closed, that
// records what the pages are told.
func placedShell(t *testing.T) (*shell, *[]appearance) {
	t.Helper()
	windowsSettleLate(t, false)
	s := shellWith(t, &fakeShortcuts{})
	s.server = newServer()
	s.inbox = newInbox(s.server, "", func() {})
	panel := newFakeWindow()
	panel.visible = false
	s.bubble, s.panel = newFakeWindow(), panel
	s.screens = func() []*application.Screen {
		return []*application.Screen{
			{IsPrimary: true, WorkArea: application.Rect{Width: 1440, Height: 900}},
			{WorkArea: application.Rect{X: 1440, Width: 1920, Height: 1080}},
		}
	}
	var mu sync.Mutex
	told := []appearance{}
	s.tell = func(looks appearance) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, looks)
	}
	return s, &told
}

// windowsSettleLate makes the test run as on a system whose window manager
// places a window after it shows, or as on one that keeps its place.
func windowsSettleLate(t *testing.T, late bool) {
	t.Helper()
	before := settlesLate
	settlesLate = late
	t.Cleanup(func() { settlesLate = before })
}

// listWaiting is a list where the conversations named by ids wait for the person.
func listWaiting(count int, ids ...string) []byte {
	rows := []string{`{"tool":"claude","id":"calm","state":"active"}`}
	for _, id := range ids {
		rows = append(rows, `{"tool":"claude","id":"`+id+`","state":"blocked"}`)
	}
	return []byte(`{"needsYou":` + strconv.Itoa(count) + `,"conversations":[` + strings.Join(rows, ",") + `]}`)
}

func TestPresence_StartsShown(t *testing.T) {
	s, _ := placedShell(t)
	if got := s.appearance().Presence; got != shown {
		t.Errorf("presence = %q; want shown", got)
	}
}

func TestHide_TakesTheCircleAndTheListOffTheScreenAndTellsThePages(t *testing.T) {
	s, told := placedShell(t)
	bubble := s.bubble.(*fakeWindow)
	s.panel.Show()

	if !s.setPresence(hidden) {
		t.Error("hiding a shown companion reported no change")
	}

	if bubble.IsVisible() || s.panel.IsVisible() {
		t.Errorf("circle visible %v, list visible %v; want both off the screen", bubble.IsVisible(), s.panel.IsVisible())
	}
	if bubble.moves != 0 {
		t.Errorf("hiding moved the circle %d times", bubble.moves)
	}
	if last := (*told)[len(*told)-1]; last.Presence != hidden {
		t.Errorf("the pages were last told %+v; want hidden", last)
	}
	if s.setPresence(hidden) {
		t.Error("hiding a hidden companion reported a change")
	}
}

func TestHide_KeepsReading(t *testing.T) {
	s, _, _ := hideableShell(t)
	s.inbox.start()
	waitFor(t, "the first list", func() bool { return len(s.inbox.held()) > 0 })

	s.setPresence(hidden)

	if s.server.resting.Load() {
		t.Error("the server stopped when the companion hid")
	}
	s.inbox.mu.Lock()
	polling := s.inbox.stopPoll != nil
	s.inbox.mu.Unlock()
	if !polling || len(s.inbox.held()) == 0 {
		t.Error("the reading stopped when the companion hid")
	}
}

func TestShowingAgain_PutsTheCircleWhereItWas(t *testing.T) {
	s, _ := placedShell(t)
	bubble := s.bubble.(*fakeWindow)
	bubble.x, bubble.y = 300, 200

	s.setPresence(hidden)
	s.comeBack()

	if !bubble.IsVisible() || bubble.x != 300 || bubble.y != 200 {
		t.Errorf("circle visible %v at %d,%d; want shown at 300,200", bubble.IsVisible(), bubble.x, bubble.y)
	}
	if bubble.moves != 0 {
		t.Errorf("the circle was moved %d times though the system kept its place", bubble.moves)
	}
}

func TestShowingAgain_UndoesASystemThatMovedTheCircle(t *testing.T) {
	s, _ := placedShell(t)
	bubble := s.bubble.(*fakeWindow)
	bubble.x, bubble.y = 300, 200
	bubble.showsAt = &point{X: 0, Y: 0}

	s.setPresence(hidden)
	s.comeBack()

	if bubble.x != 300 || bubble.y != 200 {
		t.Errorf("circle at %d,%d; want back at 300,200", bubble.x, bubble.y)
	}
}

func TestShowingAgain_KeepsTheCircleFromAWindowManagerThatPlacesItLater(t *testing.T) {
	s, _ := placedShell(t)
	windowsSettleLate(t, true)
	bubble := s.bubble.(*fakeWindow)
	bubble.x, bubble.y = 300, 200
	bubble.managedAt = &point{X: 594, Y: 370}

	s.setPresence(hidden)
	s.comeBack()
	bubble.manage()

	if bubble.x != 300 || bubble.y != 200 {
		t.Errorf("circle at %d,%d; want back at 300,200", bubble.x, bubble.y)
	}
}

func TestShowingAgain_KeepsThePlaceOfACircleHiddenBeforeItArrived(t *testing.T) {
	s, _ := placedShell(t)
	windowsSettleLate(t, true)
	bubble := s.bubble.(*fakeWindow)
	bubble.x, bubble.y = 300, 200
	s.setPresence(hidden)
	s.comeBack()
	bubble.x, bubble.y = 0, 0

	s.setPresence(hidden)
	s.comeBack()

	if bubble.x != 300 || bubble.y != 200 {
		t.Errorf("circle at %d,%d; want back at 300,200", bubble.x, bubble.y)
	}
}

func TestPresence_IsNeverSaved(t *testing.T) {
	for _, p := range []presence{hidden, fadedBack} {
		t.Run(string(p), func(t *testing.T) {
			s, _ := placedShell(t)
			s.listRead(listWaiting(0))
			s.setPresence(hidden)
			if p == fadedBack {
				s.listRead(listWaiting(1, "new"))
			}
			if got := s.presenceNow(); got != p {
				t.Fatalf("presence = %q; want %q", got, p)
			}
			if err := s.setDimWhenIdle(true); err != nil {
				t.Fatal(err)
			}

			data, err := os.ReadFile(s.settingsPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "presence") || strings.Contains(string(data), string(p)) {
				t.Errorf("the settings file holds the presence: %s", data)
			}
			saved, err := readSettings(s.settingsPath)
			if err != nil {
				t.Fatal(err)
			}
			if saved.appearance().Presence != shown {
				t.Error("a restart would not start shown")
			}
		})
	}
}

func TestHidden_ANewWaitingConversationBringsTheCircleBackFadedWithoutTheList(t *testing.T) {
	s, told := placedShell(t)
	bubble, panel := s.bubble.(*fakeWindow), s.panel.(*fakeWindow)
	s.listRead(listWaiting(1, "old"))
	s.setPresence(hidden)

	s.listRead(listWaiting(2, "old", "new"))

	if got := s.presenceNow(); got != fadedBack {
		t.Fatalf("presence = %q; want faded", got)
	}
	if !bubble.IsVisible() || bubble.focused {
		t.Errorf("circle visible %v, focused %v; want shown without the keys", bubble.IsVisible(), bubble.focused)
	}
	if panel.IsVisible() || panel.focused {
		t.Error("the list opened or took the keys")
	}
	if last := (*told)[len(*told)-1]; last.Presence != fadedBack {
		t.Errorf("the pages were last told %+v; want faded", last)
	}
}

func TestHidden_ACircleThatComesBackLeavesTheKeysWhereItCan(t *testing.T) {
	for name, can := range map[string]bool{"X11": true, "Wayland": false} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			bubble := s.bubble.(*fakeWindow)
			quietly := 0
			s.showQuietly = func() bool {
				if can {
					quietly++
					bubble.visible = true
				}
				return can
			}
			s.listRead(listWaiting(0))
			s.setPresence(hidden)

			s.listRead(listWaiting(1, "new"))

			if !bubble.IsVisible() || (quietly == 1) != can || (bubble.shows == 0) != can {
				t.Errorf("circle visible %v, shown %d times quietly and %d times as any window", bubble.IsVisible(), quietly, bubble.shows)
			}
			if can && !bubble.onTop {
				t.Error("the circle no longer stays on top")
			}
		})
	}
}

func TestHidden_ConversationsAlreadyWaitingKeepItHidden(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(2, "a", "b"))
	s.setPresence(hidden)

	s.listRead(listWaiting(2, "a", "b"))
	s.listRead(listWaiting(1, "a"))

	if got := s.presenceNow(); got != hidden {
		t.Errorf("presence = %q; want hidden", got)
	}
}

func TestHidden_OneWaitingWhileAnotherStopsStillBringsItBack(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(1, "a"))
	s.setPresence(hidden)

	s.listRead(listWaiting(1, "b"))

	if got := s.presenceNow(); got != fadedBack {
		t.Errorf("presence = %q; want faded: b started waiting as a stopped", got)
	}
}

// listWith is a list where the conversations named by ids wait, with extra fields such as a note.
func listWith(extra string, ids ...string) []byte {
	list := string(listWaiting(len(ids), ids...))
	return []byte(`{` + extra + `,` + list[1:])
}

func TestHidden_AListThatReadLessIsANewBaselineNotNews(t *testing.T) {
	for name, tc := range map[string]struct{ row, gap string }{
		"marks":       {`{"tool":"claude","app":"cli","id":"a","state":"blocked"}`, `"marksNote":"could not read the marks",`},
		"cloud":       {`{"tool":"claude","app":"cloud","id":"a","state":"blocked"}`, `"cloudNote":"claude.ai did not answer",`},
		"cursor read": {`{"tool":"cursor","app":"ide","id":"a","state":"blocked"}`, `"tools":[{"tool":"cursor","found":false,"note":"locked"}],`},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			full := []byte(`{"tools":[{"tool":"cursor","found":true}],"conversations":[` + tc.row + `]}`)
			s.listRead(full)
			s.setPresence(hidden)

			s.listRead([]byte(`{` + tc.gap + `"conversations":[]}`))
			s.listRead(full)

			if got := s.presenceNow(); got != hidden {
				t.Errorf("presence = %q; want hidden: the full list again is nothing new", got)
			}
		})
	}
}

func TestHidden_ALocalWaitInTheReadWhereTheCloudFlipsStillBringsItBack(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(1, "a"))
	s.setPresence(hidden)

	s.listRead(listWith(`"cloudNote":"no claude.ai sign-in"`, "a", "b"))

	if got := s.presenceNow(); got != fadedBack {
		t.Errorf("presence = %q; want faded: b is local and the local store read the same", got)
	}
}

func TestHidden_AStandingNoteStillLetsANewWaitBringItBack(t *testing.T) {
	note := `"cloudNote":"no claude.ai sign-in"`
	s, _ := placedShell(t)
	s.listRead(listWith(note, "a"))
	s.setPresence(hidden)

	s.listRead(listWith(note, "a", "b"))

	if got := s.presenceNow(); got != fadedBack {
		t.Errorf("presence = %q; want faded: b started waiting under the same note", got)
	}
}

func TestHidden_AnUnreadableListChangesNothing(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(1, "a"))
	s.setPresence(hidden)

	s.listRead(nil)
	s.listRead([]byte(`not json`))
	s.listRead(listWaiting(1, "a"))

	if got := s.presenceNow(); got != hidden {
		t.Errorf("presence = %q; want hidden", got)
	}
}

func TestHidden_TheFirstListAfterAStartDoesNotBringItBack(t *testing.T) {
	s, _ := placedShell(t)
	s.setPresence(hidden)

	s.listRead(listWaiting(3, "a", "b", "c"))

	if got := s.presenceNow(); got != hidden {
		t.Errorf("presence = %q; want hidden: nothing was known to wait before", got)
	}
}

func TestShown_ANewWaitingConversationChangesNothing(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(0))

	s.listRead(listWaiting(1, "new"))

	if got := s.presenceNow(); got != shown {
		t.Errorf("presence = %q; want shown", got)
	}
}

func TestFaded_AClickOrTheShortcutRestoresFullColorWithTheList(t *testing.T) {
	s, told := placedShell(t)
	s.listRead(listWaiting(0))
	s.setPresence(hidden)
	s.listRead(listWaiting(1, "new"))

	s.togglePanel()

	if got := s.presenceNow(); got != shown {
		t.Errorf("presence = %q; want shown", got)
	}
	if !s.panel.IsVisible() {
		t.Error("the list did not open")
	}
	if last := (*told)[len(*told)-1]; last.Presence != shown {
		t.Errorf("the pages were last told %+v; want shown", last)
	}
	s.listRead(listWaiting(2, "new", "newer"))
	if got := s.presenceNow(); got != shown {
		t.Errorf("presence = %q after more waiting; want it to stay shown", got)
	}
}

func TestFaded_HidingAgainHidesIt(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(0))
	s.setPresence(hidden)
	s.listRead(listWaiting(1, "new"))

	s.hide()

	if got := s.presenceNow(); got != hidden || s.bubble.IsVisible() {
		t.Errorf("presence = %q, circle visible %v; want hidden", got, s.bubble.IsVisible())
	}
	s.listRead(listWaiting(1, "new"))
	if got := s.presenceNow(); got != hidden {
		t.Errorf("presence = %q; the same waiting brought it back again", got)
	}
}

func TestHideRoute_AnswersNoContentAndHides(t *testing.T) {
	s, _ := placedShell(t)
	routes := s.routes(s.inbox, fstest.MapFS{})

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/hide", nil))

	if rec.Code != http.StatusNoContent || s.presenceNow() != hidden {
		t.Errorf("POST /api/hide = %d, presence %q", rec.Code, s.presenceNow())
	}
	if s.bubble.IsVisible() || s.panel.IsVisible() {
		t.Error("the circle or the list stayed on the screen")
	}
}

func TestShortcut_BringsAHiddenCompanionBackWithItsList(t *testing.T) {
	s, _ := placedShell(t)
	s.setPresence(hidden)

	s.togglePanel()

	if s.presenceNow() != shown || !s.bubble.IsVisible() || !s.panel.IsVisible() {
		t.Errorf("after the shortcut: presence %q, circle %v, list %v; want shown with the list", s.presenceNow(), s.bubble.IsVisible(), s.panel.IsVisible())
	}
}

func TestSendShortcut_BringsAHiddenCompanionBackWithTheListToSend(t *testing.T) {
	s, _ := placedShell(t)
	s.setPresence(hidden)
	panel := s.panel.(*fakeWindow)
	panel.mu.Lock()
	panel.events = nil
	panel.mu.Unlock()

	_, send := s.shortcutSlots()
	send.pressed()

	if s.presenceNow() != shown || !s.bubble.IsVisible() || !panel.IsVisible() || !panel.IsFocused() {
		t.Errorf("presence %q, circle %v, list %v, focused %v", s.presenceNow(), s.bubble.IsVisible(), panel.IsVisible(), panel.IsFocused())
	}
	if strings.Join(panel.events, ",") != eventSendShown {
		t.Errorf("events = %v; want only %s", panel.events, eventSendShown)
	}
}

func TestSendShortcut_KeepsAnOpenListOpenAndTellsItToSend(t *testing.T) {
	s, _ := placedShell(t)
	s.togglePanel()
	panel := s.panel.(*fakeWindow)

	_, send := s.shortcutSlots()
	send.pressed()

	if !panel.IsVisible() || strings.Join(panel.events, ",") != eventPanelShown+","+eventSendShown {
		t.Errorf("list %v, events %v; want it open and told to send", panel.IsVisible(), panel.events)
	}
}

func TestSecondStart_BringsAHiddenCompanionBack(t *testing.T) {
	s, _ := placedShell(t)
	s.setPresence(hidden)

	s.secondStart(application.SecondInstanceData{Args: []string{"companion"}})

	if s.presenceNow() != shown || !s.bubble.IsVisible() || !s.panel.IsVisible() {
		t.Errorf("after a second start: presence %q, circle %v, list %v; want shown with the list", s.presenceNow(), s.bubble.IsVisible(), s.panel.IsVisible())
	}
}

func TestShortcut_KeepsTheListOpenThoughTheReturningCircleReportsMoves(t *testing.T) {
	s, _ := placedShell(t)
	bubble := s.bubble.(*fakeWindow)
	bubble.showsAt = &point{X: 0, Y: 0}
	s.setPresence(hidden)

	s.togglePanel()
	for range bubble.reportedMoves {
		s.bubbleMoved()
	}

	if !s.panel.IsVisible() {
		t.Error("the circle's return closed the list the shortcut opened")
	}
}

func TestShortcut_OpensTheListBesideAReturningCircleStillOnItsWay(t *testing.T) {
	for name, tc := range map[string]struct{ circle, list point }{
		"on the first screen":  {circle: point{X: 200, Y: 100}, list: point{X: 296, Y: 100}},
		"on the second screen": {circle: point{X: 1640, Y: 100}, list: point{X: 1736, Y: 100}},
		"on an unplugged one":  {circle: point{X: 9000, Y: 9000}, list: point{X: 888, Y: 252}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			windowsSettleLate(t, true)
			bubble := s.bubble.(*fakeWindow)
			bubble.SetPosition(tc.circle.X, tc.circle.Y)
			s.setPresence(hidden)
			bubble.reports = &point{}

			s.togglePanel()

			if x, y := s.panel.Position(); x != tc.list.X || y != tc.list.Y {
				t.Errorf("list at (%d, %d), want %v beside the circle", x, y, tc.list)
			}
		})
	}
}

func TestPutShownBubble_BringsAListThatOpenedBeforeTheCircle(t *testing.T) {
	s, _ := placedShell(t)
	windowsSettleLate(t, true)
	s.bubble.(*fakeWindow).reports = &point{}
	s.togglePanel()

	s.putShownBubble(point{X: 200, Y: 100})

	if x, y := s.panel.Position(); x != 296 || y != 100 {
		t.Errorf("list at (%d, %d), want (296, 100) beside the circle", x, y)
	}
}

func TestBubbleMoved_KeepsAnOpenListBesideTheCircle(t *testing.T) {
	s, _ := placedShell(t)
	s.togglePanel()
	s.bubble.SetPosition(200, 100)
	panel := s.panel.(*fakeWindow)
	shows := panel.shows

	s.bubbleMoved()

	if !panel.IsVisible() || panel.shows != shows {
		t.Error("dragging closed or reopened the list")
	}
	x, y := panel.Position()
	if x != 296 || y != 100 {
		t.Errorf("list at (%d, %d), want (296, 100) beside the circle", x, y)
	}
}

func TestTogglePanel_OpensTheListBesideTheCircleWhereAHiddenWindowCannotMove(t *testing.T) {
	s, _ := placedShell(t)
	panel := s.panel.(*fakeWindow)
	panel.x, panel.y = 0, 0
	panel.dropsHiddenMoves = true
	s.bubble.SetPosition(200, 100)

	s.togglePanel()

	if x, y := panel.Position(); x != 296 || y != 100 {
		t.Errorf("list at (%d, %d), want (296, 100) beside the circle", x, y)
	}
}

func TestTogglePanel_KeepsTheListFromAWindowManagerThatPlacesItLater(t *testing.T) {
	s, _ := placedShell(t)
	windowsSettleLate(t, true)
	panel := s.panel.(*fakeWindow)
	panel.managedAt = &point{X: 424, Y: 104}
	s.bubble.SetPosition(200, 100)

	s.togglePanel()
	panel.manage()

	if x, y := panel.Position(); x != 296 || y != 100 {
		t.Errorf("list at (%d, %d), want (296, 100) beside the circle", x, y)
	}
}

func TestBubbleMoved_LeavesAClosedListClosed(t *testing.T) {
	s, _ := placedShell(t)
	s.bubbleMoved()
	if s.panel.IsVisible() {
		t.Error("dragging opened a closed list")
	}
}

func TestAppReopened_BringsAHiddenCompanionBackInsteadOfTheSystem(t *testing.T) {
	s, _ := placedShell(t)
	s.setPresence(hidden)
	canceled := false

	s.appReopened(func() { canceled = true })

	if !canceled {
		t.Error("the system was left to show the windows itself")
	}
	waitFor(t, "the companion to come back", func() bool { return s.presenceNow() == shown })
	waitFor(t, "the list to open", s.panel.IsVisible)
}

func TestAppReopened_OpensTheListOfAShownCompanionBesideTheCircle(t *testing.T) {
	s, _ := placedShell(t)
	s.bubble.SetPosition(200, 100)
	canceled := false

	s.appReopened(func() { canceled = true })

	if !canceled {
		t.Error("the system was left to show the list itself")
	}
	waitFor(t, "the list to open", s.panel.IsVisible)
	waitFor(t, "the list to take the keyboard", s.panel.IsFocused)
	if x, y := s.panel.Position(); x != 296 || y != 100 {
		t.Errorf("list at (%d, %d), want (296, 100) beside the circle", x, y)
	}
}

func TestGetAppearance_SaysThePresence(t *testing.T) {
	s, _ := placedShell(t)
	s.setPresence(hidden)

	rec := httptest.NewRecorder()
	s.getAppearance(rec, httptest.NewRequest(http.MethodGet, "/api/appearance", nil))

	if body := strings.TrimSpace(rec.Body.String()); body != `{"animate":true,"dimWhenIdle":false,"smallCompanion":false,"presence":"hidden"}` {
		t.Errorf("appearance = %s", body)
	}
}

func TestShowRoute_LeavesAHiddenOrFadedCompanionAlone(t *testing.T) {
	// The list asks to show itself again when an open fails, which can be
	// long after hiding. Only the shortcut, a click or a second start brings it back.
	s, told := placedShell(t)
	s.setPresence(hidden)
	toldBefore := len(*told)
	routes := s.routes(s.inbox, fstest.MapFS{})

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/panel/show", nil))

	if rec.Code != http.StatusNoContent || s.panel.IsVisible() || s.bubble.IsVisible() {
		t.Errorf("POST /api/panel/show = %d, list %v; want 204 and nothing shown", rec.Code, s.panel.IsVisible())
	}
	if s.presenceNow() != hidden || len(*told) != toldBefore {
		t.Error("showing the list brought a hidden companion back")
	}
}

func TestShowPanel_ClaimsTheKeysFirstUnlessItLeavesThem(t *testing.T) {
	s, _ := placedShell(t)
	claims, claimsAtShow := 0, 0
	s.claimKeys = func() { claims++ }
	s.panel.(*fakeWindow).onShow = func(point) { claimsAtShow = claims }

	s.togglePanel()

	if claimsAtShow != 1 {
		t.Errorf("the list showed after %d claims of the keys, want 1", claimsAtShow)
	}
	s.hidePanel()
	s.showPanelFocused(eventPanelShown, false)
	if claims != 1 {
		t.Error("a list that leaves the keys where they are claimed them")
	}
}

func TestPeekRoute_ShowsTheListWithoutTakingTheKeys(t *testing.T) {
	quiet := peeksQuietly
	peeksQuietly = true
	t.Cleanup(func() { peeksQuietly = quiet })
	s, _ := placedShell(t)
	routes := s.routes(s.inbox, fstest.MapFS{})

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/panel/peek", nil))

	panel := s.panel.(*fakeWindow)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"shown":true}` || !panel.IsVisible() || panel.IsFocused() {
		t.Errorf("POST /api/panel/peek = %d %s, shown %v, focused %v; want shown and not focused", rec.Code, rec.Body, panel.IsVisible(), panel.IsFocused())
	}

	s.setPresence(hidden)
	s.hidePanel()
	hidden := httptest.NewRecorder()
	routes.ServeHTTP(hidden, httptest.NewRequest(http.MethodPost, "/api/panel/peek", nil))
	if panel.IsVisible() || strings.TrimSpace(hidden.Body.String()) != `{"shown":false}` {
		t.Errorf("a peek brought the list of a hidden companion back, or said it did: %s", hidden.Body)
	}

	s.setPresence(shown)
	peeksQuietly = false
	routes.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/panel/peek", nil))
	if panel.IsVisible() {
		t.Error("where a shown window may take the keys, a peek shows nothing")
	}
}

func TestWaiting_Gained(t *testing.T) {
	ab := waiting{ids: map[string]string{"a": "claude", "b": "claude"}}
	cases := []struct {
		name string
		now  waiting
		want bool
	}{
		{"same", ab, false},
		{"one fewer", waiting{ids: map[string]string{"a": "claude"}}, false},
		{"one more", waiting{ids: map[string]string{"a": "claude", "b": "claude", "c": "claude"}}, true},
		{"one swapped", waiting{ids: map[string]string{"a": "claude", "c": "claude"}}, true},
		{"one more, its source read differently", waiting{ids: map[string]string{"a": "claude", "b": "claude", "c": "claude"}, health: map[string]string{"claude": "false:locked"}}, false},
		{"one more, another source read differently", waiting{ids: map[string]string{"a": "claude", "b": "claude", "c": "claude"}, health: map[string]string{cloudSource: "down"}}, true},
		{"one more, marks read differently", waiting{ids: map[string]string{"a": "claude", "b": "claude", "c": "claude"}, marks: "locked"}, false},
	}
	for _, tc := range cases {
		if got := tc.now.gained(ab); got != tc.want {
			t.Errorf("%s: gained = %v; want %v", tc.name, got, tc.want)
		}
	}
}

func TestWaitingIn_ReadsBlockedAndUnreadRows(t *testing.T) {
	got, ok := waitingIn([]byte(`{"needsYou":5,"conversations":[{"tool":"claude","id":"a","state":"blocked"},{"tool":"codex","id":"b","state":"unread"},{"tool":"claude","id":"c","state":"working"}]}`), nil, time.Now())
	if !ok || len(got.ids) != 2 || got.ids["claude:a"] != "claude" || got.ids["codex:b"] != "codex" {
		t.Errorf("waitingIn = %+v, %v", got, ok)
	}
}

func TestWaitingIn_ReadsARowWithAPathConflictWhateverItsState(t *testing.T) {
	got, ok := waitingIn([]byte(`{"conversations":[{"tool":"claude","id":"a","state":"working","claimConflicts":[{"path":"a.go"}]},{"tool":"claude","id":"c","state":"working"}]}`), nil, time.Now())
	if !ok || len(got.ids) != 1 || got.ids["claude:a"] != "claude" {
		t.Errorf("waitingIn = %+v, %v", got, ok)
	}
}

func TestShowingAgain_KeepsACircleHiddenOnASecondScreenThere(t *testing.T) {
	s, _ := placedShell(t)
	bubble := s.bubble.(*fakeWindow)
	bubble.x, bubble.y = 2000, 400

	s.setPresence(hidden)
	s.comeBack()

	if bubble.x != 2000 || bubble.y != 400 {
		t.Errorf("circle at %d,%d; want back at 2000,400 on the second screen", bubble.x, bubble.y)
	}
}

func TestShowingAgain_PutsACircleNoScreenShowsAtTheDefaultPlace(t *testing.T) {
	s, _ := placedShell(t)
	bubble := s.bubble.(*fakeWindow)
	bubble.x, bubble.y = 9000, 9000

	s.setPresence(hidden)
	s.comeBack()

	wantX, wantY := defaultBubblePosition(rect{Width: 1440, Height: 900}, bubbleSide)
	if bubble.x != wantX || bubble.y != wantY {
		t.Errorf("circle at %d,%d; want the default place %d,%d", bubble.x, bubble.y, wantX, wantY)
	}
}

func TestAppReopened_BringsAFadedCompanionBackToFullColor(t *testing.T) {
	s, _ := placedShell(t)
	s.listRead(listWaiting(0))
	s.setPresence(hidden)
	s.listRead(listWaiting(1, "new"))

	s.appReopened(func() {})

	waitFor(t, "full color", func() bool { return s.presenceNow() == shown })
	waitFor(t, "the list to open", s.panel.IsVisible)
}

// hideableShell is a placedShell whose server, once started, is a fake agnostic-ai.
func hideableShell(t *testing.T) (*shell, *[]appearance, string) {
	t.Helper()
	fake := httptest.NewServer(&fakeAgnosticAI{})
	t.Cleanup(fake.Close)
	started := t.TempDir() + "/started"
	fakeCommand(t, `echo x >> "`+started+`"
echo "Serving agnostic-ai at `+fake.URL+`/"
cat > /dev/null`)
	s, told := placedShell(t)
	t.Cleanup(func() {
		s.inbox.mu.Lock()
		if s.inbox.stopPoll != nil {
			s.inbox.stopPoll()
		}
		s.inbox.mu.Unlock()
		s.server.rest()
	})
	return s, told, started
}

// slowServer is a stand-in agnostic-ai that marks its start, takes a
// moment to listen, and marks its end once its input closes.
func slowServer(t *testing.T) (began, stopped string) {
	t.Helper()
	folder := t.TempDir()
	began, stopped = filepath.Join(folder, "began"), filepath.Join(folder, "stopped")
	fakeCommand(t, `touch "`+began+`"
sleep 0.3
echo "Serving agnostic-ai at http://127.0.0.1:1/"
cat > /dev/null
touch "`+stopped+`"`)
	return began, stopped
}

func exists(path string) func() bool {
	return func() bool {
		_, err := os.Stat(path)
		return err == nil
	}
}

func TestServer_ARestWhileAServerStartsStopsThatServer(t *testing.T) {
	began, stopped := slowServer(t)
	server := newServer()
	answered := make(chan error, 1)
	go func() {
		_, err := server.address()
		answered <- err
	}()
	waitFor(t, "the start to begin", exists(began))

	rested := make(chan struct{})
	go func() {
		server.rest()
		close(rested)
	}()

	if err := <-answered; !errors.Is(err, errResting) {
		t.Errorf("address during a rest = %v; want %v", err, errResting)
	}
	<-rested
	waitFor(t, "the new server to stop", exists(stopped))
}

func TestShowingAgain_PutsASmallCircleNoScreenShowsAtItsDefaultPlace(t *testing.T) {
	s, _ := placedShell(t)
	s.settings.SmallCompanion = true
	bubble := s.bubble.(*fakeWindow)
	bubble.side = smallBubbleSide
	bubble.x, bubble.y = 9000, 9000

	s.setPresence(hidden)
	s.comeBack()

	wantX, wantY := defaultBubblePosition(rect{Width: 1440, Height: 900}, smallBubbleSide)
	if bubble.x != wantX || bubble.y != wantY {
		t.Errorf("circle at %d,%d; want the small default place %d,%d", bubble.x, bubble.y, wantX, wantY)
	}
}

func TestPlaceBubble_StartsASmallCircleAtItsDefaultPlace(t *testing.T) {
	s, _ := placedShell(t)
	s.settings.SmallCompanion = true

	s.placeBubble(nil)

	bubble := s.bubble.(*fakeWindow)
	wantX, wantY := defaultBubblePosition(rect{Width: 1440, Height: 900}, smallBubbleSide)
	if bubble.x != wantX || bubble.y != wantY {
		t.Errorf("circle at %d,%d; want the small default place %d,%d", bubble.x, bubble.y, wantX, wantY)
	}
}

func TestShowStartupBubble_PlacesTheCircleBeforeItShows(t *testing.T) {
	for name, tc := range map[string]struct {
		saved    *point
		presence presence
		want     point
		visible  bool
	}{
		"where the person left it":           {saved: &point{X: 40, Y: 60}, presence: shown, want: point{X: 40, Y: 60}, visible: true},
		"at the lower right without one":     {presence: shown, want: point{X: 1324, Y: 784}, visible: true},
		"left hidden once the person hid it": {saved: &point{X: 40, Y: 60}, presence: hidden, want: point{X: 40, Y: 60}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			s.setPresence(tc.presence)
			bubble := s.bubble.(*fakeWindow)
			bubble.visible = false
			shownAt := point{X: -1, Y: -1}
			bubble.onShow = func(at point) { shownAt = at }

			s.showStartupBubble(tc.saved)

			if got := (point{X: bubble.x, Y: bubble.y}); got != tc.want || bubble.visible != tc.visible {
				t.Errorf("circle at %v, visible %v; want %v, %v", got, bubble.visible, tc.want, tc.visible)
			}
			if tc.visible && shownAt != tc.want {
				t.Errorf("circle first shown at %v; want %v", shownAt, tc.want)
			}
			s.setPresence(shown)
			if got := (point{X: bubble.x, Y: bubble.y}); got != tc.want || !bubble.visible {
				t.Errorf("shown again at %v, visible %v; want %v", got, bubble.visible, tc.want)
			}
		})
	}
}

func TestShowStartupBubble_TakesAlongAListOpenedBeforeIt(t *testing.T) {
	s, _ := placedShell(t)
	s.bubble.(*fakeWindow).visible = false
	s.togglePanel()

	s.showStartupBubble(&point{X: 200, Y: 100})

	if x, y := s.panel.Position(); x != 296 || y != 100 {
		t.Errorf("list at (%d, %d), want (296, 100) beside the circle", x, y)
	}
}

func TestPlaceBubble_SavesOnlyWhereThePersonPutsTheCircle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := placedShell(t)
		bubble := s.bubble.(*fakeWindow)
		// No screen shows it now; it comes back with that screen.
		saved := point{X: 9000, Y: 9000}
		s.settings.Bubble = &saved
		move := func(x, y int) point {
			bubble.SetPosition(x, y)
			for _, listen := range bubble.moveListeners {
				listen(nil)
			}
			time.Sleep(savePause + time.Millisecond)
			synctest.Wait()
			s.mu.Lock()
			defer s.mu.Unlock()
			return *s.settings.Bubble
		}

		s.placeBubble(&saved)
		x, y := bubble.Position()
		start := point{X: x, Y: y}
		if got := move(start.X, start.Y); got != saved {
			t.Errorf("the start saved its own place %v over %v", got, saved)
		}
		if got, want := move(200, 100), (point{X: 200, Y: 100}); got != want {
			t.Errorf("after a drag, saved %v; want %v", got, want)
		}
		if got := move(start.X, start.Y); got != start {
			t.Errorf("after a drag back to where it started, saved %v; want %v", got, start)
		}
	})
}

func TestPanelLostFocus_KeepsTheListOnlyWhileUsingTheCompanion(t *testing.T) {
	for name, tc := range map[string]struct {
		bubbleFocused, panelFocused, insidePanel, bubblePressed, visible bool
	}{
		"focusing the bubble":       {bubbleFocused: true, visible: true},
		"returning to the panel":    {panelFocused: true, visible: true},
		"a window inside the panel": {insidePanel: true, visible: true},
		"dragging a non-key bubble": {bubblePressed: true, visible: true},
		"switching to another app":  {},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			s.togglePanel()
			bubble, panel := s.bubble.(*fakeWindow), s.panel.(*fakeWindow)
			bubble.focused, panel.focused = tc.bubbleFocused, tc.panelFocused
			s.bubblePressed = func() bool { return tc.bubblePressed }
			s.insidePanel = func() bool { return tc.insidePanel }

			s.panelLostFocus()

			if panel.IsVisible() != tc.visible {
				t.Errorf("panel visible %v, want %v", panel.IsVisible(), tc.visible)
			}
			if want := tc.visible && !tc.insidePanel; panel.IsFocused() != want {
				t.Errorf("panel focused %v, want %v", panel.IsFocused(), want)
			}
			if s.hiddenByFocusAt.IsZero() != tc.visible {
				t.Errorf("focus dismissal recorded at %v, want dismissal %v", s.hiddenByFocusAt, !tc.visible)
			}
		})
	}
}

func TestPanelLostFocus_WaitsForTheKeysOfAListThatJustOpened(t *testing.T) {
	for name, late := range map[string]bool{"where they can come later": true, "not where they come at once": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := placedShell(t)
				windowsSettleLate(t, late)
				s.togglePanel()
				panel := s.panel.(*fakeWindow)
				panel.focused = false
				time.AfterFunc(keysGuard/2, panel.Focus)

				s.panelLostFocus()

				if panel.IsVisible() != late {
					t.Errorf("the list is open %v, want %v", panel.IsVisible(), late)
				}
			})
		})
	}
}

func TestPanelLostFocus_WaitsForTheKeysWhileTheShortcutIsHeld(t *testing.T) {
	for name, keysCome := range map[string]bool{"the list gets the keys after": true, "another app gets them": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := placedShell(t)
				windowsSettleLate(t, true)
				s.shortcutsHeld.Add(1)
				s.togglePanel()
				panel := s.panel.(*fakeWindow)
				panel.focused = false
				time.AfterFunc(3*keysGuard, func() { s.shortcutsHeld.Add(-1) })
				if keysCome {
					time.AfterFunc(3*keysGuard+keysGuard/2, panel.Focus)
				}

				s.panelLostFocus()

				if panel.IsVisible() != keysCome {
					t.Errorf("the list is open %v, want %v", panel.IsVisible(), keysCome)
				}
			})
		})
	}
}

func TestPanelLostFocus_ClosesAfterANonKeyBubbleDrag(t *testing.T) {
	s, _ := placedShell(t)
	s.togglePanel()
	bubble, panel := s.bubble.(*fakeWindow), s.panel.(*fakeWindow)
	bubble.focused, panel.focused = false, false
	pressed := true
	s.bubblePressed = func() bool { return pressed }
	s.panelLostFocus()
	if !panel.IsVisible() || !panel.IsFocused() {
		t.Fatal("dragging did not leave the panel open with keyboard focus")
	}

	pressed, panel.focused = false, false
	s.panelLostFocus()
	if panel.IsVisible() || s.hiddenByFocusAt.IsZero() {
		t.Error("switching away after dragging did not dismiss the panel")
	}
}

func TestPanelLostFocus_DoesNotReopenAClosedPanel(t *testing.T) {
	s, _ := placedShell(t)
	s.bubblePressed = func() bool { return true }

	s.panelLostFocus()

	if s.panel.IsVisible() {
		t.Error("pressing the bubble reopened the panel through its focus handler")
	}
}

// macOS hides a window a moment after it is asked to, and hands the keys
// to the bubble meanwhile: the panel still reads as visible then.
func TestPanelLostFocus_DoesNotBringBackAPanelThePageHid(t *testing.T) {
	for name, hide := range map[string]func(*shell){
		"the page hid it to open a chat": func(s *shell) { s.hidePanel() },
		"the bubble was clicked again":   func(s *shell) { s.togglePanel() },
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			s.togglePanel()
			bubble, panel := s.bubble.(*fakeWindow), s.panel.(*fakeWindow)
			hide(s)
			panel.mu.Lock()
			panel.visible, panel.focused = true, false
			panel.mu.Unlock()
			bubble.focused = true

			s.panelLostFocus()

			if panel.IsFocused() {
				t.Error("a panel that was asked to hide took the keys back, which shows it again")
			}
			if panel.IsVisible() {
				t.Error("a panel that was asked to hide stayed on screen")
			}
			if !s.hiddenByFocusAt.IsZero() {
				t.Error("a hide the person asked for was recorded as a focus dismissal")
			}
		})
	}
}

func TestPanelLostFocus_KeepsAPanelShownAgainAfterAHide(t *testing.T) {
	s, _ := placedShell(t)
	s.togglePanel()
	s.hidePanel()
	s.showPanelWhileShown()
	bubble, panel := s.bubble.(*fakeWindow), s.panel.(*fakeWindow)
	bubble.focused, panel.focused = true, false

	s.panelLostFocus()

	if !panel.IsVisible() || !panel.IsFocused() {
		t.Error("focusing the bubble dismissed a panel that was shown again")
	}
}

func TestTogglePanel_OpensAListThatIsStillHiding(t *testing.T) {
	s, _ := placedShell(t)
	s.togglePanel()
	s.hidePanel()
	panel := s.panel.(*fakeWindow)
	panel.mu.Lock()
	panel.visible = true
	shows := panel.shows
	panel.mu.Unlock()

	s.togglePanel()

	panel.mu.Lock()
	defer panel.mu.Unlock()
	if panel.shows != shows+1 {
		t.Error("a click on the bubble while the list was still hiding did not open it")
	}
}

func TestHidingThePanel_TellsThePage(t *testing.T) {
	for name, hide := range map[string]func(*shell){
		"the page asked":         func(s *shell) { s.hidePanel() },
		"the bubble was clicked": func(s *shell) { s.togglePanel() },
		"a page shown unasked lost focus": func(s *shell) {
			s.mu.Lock()
			s.panelAsked = false
			s.mu.Unlock()
			s.panelLostFocus()
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := placedShell(t)
			s.togglePanel()
			panel := s.panel.(*fakeWindow)
			panel.mu.Lock()
			panel.focused, panel.events = false, nil
			panel.mu.Unlock()

			hide(s)

			panel.mu.Lock()
			defer panel.mu.Unlock()
			if panel.visible || strings.Join(panel.events, ",") != eventPanelHidden {
				t.Errorf("visible %v, events %v; want it hidden and told once", panel.visible, panel.events)
			}
		})
	}
}
