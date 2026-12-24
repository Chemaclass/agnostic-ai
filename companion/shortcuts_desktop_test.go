package main

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/godbus/dbus/v5"
)

// heardLines keeps lines from several goroutines in order.
type heardLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *heardLines) add(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

// takes checks the lines since the last time.
func (l *heardLines) takes(t *testing.T, what string, want ...string) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Equal(l.lines, want) {
		t.Errorf("%s:\n  %s\nwant:\n  %s", what, strings.Join(l.lines, "\n  "), strings.Join(want, "\n  "))
	}
	l.lines = nil
}

// fakeDesktop stands in for the services of the session bus.
type fakeDesktop struct {
	// connection guards signals, which is nil without a connection.
	connection sync.Mutex
	signals    chan<- *dbus.Signal
	heard      heardLines
	// nameless is how often the desktop does not know the companion yet.
	nameless int
	// old is a portal that cannot be told a name.
	old bool
	// refusal ends a call before it becomes a question.
	refusal error
	// code and answer say what comes of a question for shortcuts.
	code   uint32
	answer func(asked []portalShortcut) map[string]dbus.Variant
	// thinks is how long the person takes to answer.
	thinks   time.Duration
	sessions int
	plasma   *fakePlasma
}

// fakePlasma stands in for KDE's shortcut service.
type fakePlasma struct {
	// stored are the names with keys, and those without.
	stored map[string]bool
	active bool
	// others are the actions of other components: component, name, "", text.
	others [][]string
	// emptied says since when a component has no actions; Plasma drops it
	// half a second later.
	emptied map[any]time.Time
	// keeps makes it leave an action it is asked to remove.
	keeps bool
}

var (
	errNoSuchService   = dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Body: []any{"no such service"}}
	errNoSuchComponent = dbus.Error{Name: "org.kde.kglobalaccel.NoSuchComponent", Body: []any{"no such component"}}
)

func (f *fakeDesktop) Names() []string { return []string{":1.42"} }

func (f *fakeDesktop) Signal(signals chan<- *dbus.Signal) {
	f.connection.Lock()
	defer f.connection.Unlock()
	f.signals = signals
}

func (f *fakeDesktop) AddMatchSignal(...dbus.MatchOption) error { return nil }

func (f *fakeDesktop) Connected() bool {
	f.connection.Lock()
	defer f.connection.Unlock()
	return f.signals != nil
}

func (f *fakeDesktop) Close() error {
	f.connection.Lock()
	defer f.connection.Unlock()
	close(f.signals)
	f.signals = nil
	return nil
}

func (f *fakeDesktop) send(signal *dbus.Signal) {
	f.connection.Lock()
	defer f.connection.Unlock()
	if f.signals != nil {
		f.signals <- signal
	}
}

func (f *fakeDesktop) Object(service string, path dbus.ObjectPath) dbus.BusObject {
	return fakeService{desktop: f, service: service, path: path}
}

func (f *fakeDesktop) signal(name string, session string, body ...any) {
	f.send(&dbus.Signal{Name: portalShortcuts + "." + name, Path: portalPath, Body: append([]any{dbus.ObjectPath(session)}, body...)})
	synctest.Wait()
}

// owner says that the desktop's service now runs as another process, or not at all.
func (f *fakeDesktop) owner(before, now string) {
	f.send(&dbus.Signal{Name: "org.freedesktop.DBus.NameOwnerChanged", Path: "/org/freedesktop/DBus", Body: []any{portalName, before, now}})
	passes(time.Minute)
}

func (f *fakeDesktop) press(session, name string) {
	f.signal("Activated", session, name, uint64(1), map[string]dbus.Variant{})
}

func (f *fakeDesktop) release(session, name string) {
	f.signal("Deactivated", session, name, uint64(2), map[string]dbus.Variant{})
}

// holding lists the shortcuts of names as the portal does, with keys for each.
func holding(keys string, names ...string) []portalShortcut {
	var shortcuts []portalShortcut
	for _, name := range names {
		shortcuts = append(shortcuts, portalShortcut{Name: name, Details: map[string]dbus.Variant{"trigger_description": dbus.MakeVariant(keys)}})
	}
	return shortcuts
}

func gives(keys string) func([]portalShortcut) map[string]dbus.Variant {
	return func(asked []portalShortcut) map[string]dbus.Variant {
		var names []string
		for _, one := range asked {
			names = append(names, one.Name)
		}
		return map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(holding(keys, names...))}
	}
}

func saysNothing([]portalShortcut) map[string]dbus.Variant { return map[string]dbus.Variant{} }

// givesNoKeys is GNOME's answer for shortcuts whose keys the person removed.
func givesNoKeys(asked []portalShortcut) map[string]dbus.Variant {
	for i := range asked {
		asked[i].Details = map[string]dbus.Variant{}
	}
	return map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(asked)}
}

type fakeService struct {
	dbus.BusObject
	desktop *fakeDesktop
	service string
	path    dbus.ObjectPath
}

func (f fakeService) Call(method string, flags dbus.Flags, args ...any) *dbus.Call {
	return f.CallWithContext(context.Background(), method, flags, args...)
}

func (f fakeService) CallWithContext(_ context.Context, method string, flags dbus.Flags, args ...any) *dbus.Call {
	d := f.desktop
	name := method[strings.LastIndex(method, ".")+1:]
	if f.service != portalName {
		if d.plasma == nil || flags&dbus.FlagNoAutoStart == 0 {
			return &dbus.Call{Err: errNoSuchService}
		}
		said := d.plasma.says(d, name, args)
		if said == nil {
			return &dbus.Call{Err: errNoSuchComponent}
		}
		return &dbus.Call{Body: []any{said}}
	}
	switch name {
	case "Register":
		if d.old {
			return &dbus.Call{Err: dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Body: []any{"No such interface"}}}
		}
		if d.nameless > 0 {
			d.nameless--
			return &dbus.Call{Err: dbus.Error{Name: "org.freedesktop.portal.Error.Failed", Body: []any{"App info not found"}}}
		}
		d.heard.add("register %s", args[0])
		return &dbus.Call{}
	case "Close":
		d.heard.add("close %s", path.Base(string(f.path)))
		return &dbus.Call{}
	}
	if d.refusal != nil {
		return &dbus.Call{Err: d.refusal}
	}
	options := args[len(args)-1].(map[string]dbus.Variant)
	request := portalPath + "/request/1_42/" + dbus.ObjectPath(options["handle_token"].Value().(string))
	answer := func(code uint32, results map[string]dbus.Variant) {
		d.send(&dbus.Signal{Name: portalRequest + ".Response", Path: request, Body: []any{code, results}})
	}
	switch name {
	case "CreateSession":
		d.sessions++
		answer(0, map[string]dbus.Variant{"session_handle": dbus.MakeVariant(fmt.Sprintf("/session/%d", d.sessions))})
	case "ListShortcuts":
		var stored []portalShortcut
		for name, keys := range d.plasma.stored {
			stored = append(stored, holding(map[bool]string{true: "some keys"}[keys], name)...)
		}
		answer(0, map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(stored)})
	case "BindShortcuts":
		asked := args[1].([]portalShortcut)
		for _, one := range asked {
			d.heard.add("%s: %s = %s (%s)", args[0], one.Name, one.Details["preferred_trigger"].Value(), one.Details["description"].Value())
		}
		says := d.answer
		if says == nil {
			says = gives("some keys")
		}
		go func() {
			time.Sleep(d.thinks)
			answer(d.code, says(asked))
		}()
	}
	return &dbus.Call{}
}

func (p *fakePlasma) says(d *fakeDesktop, method string, args []any) any {
	switch method {
	case "getComponent":
		if p.keeps && args[0] != linuxAppID {
			d.heard.add("is %s gone", args[0])
		}
		if since, empty := p.emptied[args[0]]; empty && time.Since(since) >= 500*time.Millisecond {
			d.heard.add("dropped %s", args[0])
			return nil
		}
		return dbus.ObjectPath("/component/companion")
	case "isActive":
		return p.active
	case "shortcutKeys":
		switch keys, known := p.stored[args[0].([]string)[1]]; {
		case !known:
			return [][]any{}
		case !keys:
			return [][]any{{[]int32{0, 0, 0, 0}}}
		}
		return [][]any{{[]int32{1, 0, 0, 0}}}
	case "allMainComponents":
		return [][]string{{"org.kde.konsole", "Konsole", "", ""}, {"kwin", "KWin", "", ""}, {"token_wails_session_1", "token_wails_session_1", "", ""}}
	case "allActionsForComponent":
		return slices.DeleteFunc(slices.Clone(p.others), func(action []string) bool { return action[0] != args[0].([]string)[0] })
	case "unregister":
		d.heard.add("unregister %s %s", args...)
		if p.keeps {
			return false
		}
		p.others = slices.DeleteFunc(p.others, func(action []string) bool { return action[0] == args[0] && action[1] == args[1] })
		if !slices.ContainsFunc(p.others, func(action []string) bool { return action[0] == args[0] }) {
			p.emptied = map[any]time.Time{args[0]: time.Now()}
		}
		return true
	}
	panic("no answer to " + method)
}

// askDesktop runs test with shortcuts that desktop decides on, and what
// the companion was told about each of them.
func askDesktop(t *testing.T, desktop *fakeDesktop, test func(shortcuts *desktopShortcuts, told *heardLines)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var told heardLines
		shortcuts := newDesktopShortcuts(func() (sessionBus, error) { return desktop, nil }, func(keys string, problem error) {
			told.add("%s: %v", keys, problem)
		})
		test(shortcuts, &told)
		_ = desktop.Close()
	})
}

func openShortcut(keys string, pressed func()) globalShortcut {
	return globalShortcut{keys: keys, action: "open-list", text: "Open the list", pressed: pressed}
}

func sendShortcut(keys string, pressed func()) globalShortcut {
	return globalShortcut{keys: keys, action: "send-text", text: "Send the text", pressed: pressed}
}

func passes(while time.Duration) {
	time.Sleep(while)
	synctest.Wait()
}

func TestDesktopShortcuts_AsksOnceForEverythingWanted(t *testing.T) {
	desktop := &fakeDesktop{}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		_ = shortcuts.Register(sendShortcut("Ctrl+Shift+V", nil))
		passes(time.Minute)

		desktop.heard.takes(t, "the desktop heard",
			"register "+linuxAppID,
			"/session/1: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)",
			"/session/1: send-text-ctrl-shift-v = CTRL+SHIFT+v (Send the text)",
		)
		told.takes(t, "the companion heard", "Ctrl+Alt+Space: <nil>", "Ctrl+Shift+V: <nil>")
	})
}

func TestDesktopShortcuts_AsksForChangedKeysUnderANewName(t *testing.T) {
	for name, desktop := range map[string]*fakeDesktop{
		"after keys that worked": {},
		// The settings give back only keys that worked.
		"after keys it did not allow": {code: 1, answer: saysNothing},
	} {
		t.Run(name, func(t *testing.T) {
			askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
				_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
				passes(time.Minute)
				desktop.heard.takes(t, "the desktop first heard", "register "+linuxAppID, "/session/1: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)")
				told.takes(t, "the companion first heard", "Ctrl+Alt+Space: "+map[bool]string{true: "<nil>", false: errDesktopRefused.Error()}[desktop.code == 0])
				worked := desktop.code == 0
				desktop.code, desktop.answer = 0, nil

				_ = shortcuts.Register(openShortcut("Ctrl+Alt+J", nil))
				if worked {
					_ = shortcuts.Unregister("Ctrl+Alt+Space")
				}
				passes(time.Minute)

				desktop.heard.takes(t, "the desktop heard", "close 1", "/session/2: open-list-ctrl-alt-j = CTRL+ALT+j (Open the list)")
				told.takes(t, "the companion heard", "Ctrl+Alt+J: <nil>")
			})
		})
	}
}

func TestDesktopShortcuts_SaysWhetherTheKeysWork(t *testing.T) {
	noService := dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Body: []any{"No such interface"}}
	noName := dbus.Error{Name: "org.freedesktop.portal.Error.NotAllowed", Body: []any{"An app id is required"}}
	other := dbus.Error{Name: "org.freedesktop.portal.Error.Failed", Body: []any{"it failed"}}
	for name, tc := range map[string]struct {
		desktop *fakeDesktop
		want    string
	}{
		"allowed":                         {&fakeDesktop{}, "<nil>"},
		"allowed, with GNOME 48's code":   {&fakeDesktop{code: 2}, "<nil>"},
		"allowed, without a list":         {&fakeDesktop{answer: saysNothing}, "<nil>"},
		"not allowed":                     {&fakeDesktop{code: 1, answer: saysNothing}, "your desktop did not allow it; choose the keys again to be asked again"},
		"not allowed on GNOME":            {&fakeDesktop{code: 2, answer: saysNothing}, "your desktop did not allow it; choose the keys again to be asked again"},
		"allowed by an older desktop":     {&fakeDesktop{old: true}, "<nil>"},
		"not allowed by an older desktop": {&fakeDesktop{old: true, code: 1, answer: saysNothing}, "your desktop did not allow it; choose the keys again to be asked again"},
		"allowed without keys":            {&fakeDesktop{answer: givesNoKeys}, "your desktop does not give the companion these keys; choose others"},
		"left to the person, on Hyprland": {&fakeDesktop{answer: gives("")}, "your desktop leaves the keys to you; set them in its settings"},
		"no shortcuts at all":             {&fakeDesktop{refusal: noService}, "your desktop gives apps no shortcuts"},
		"another refusal":                 {&fakeDesktop{refusal: other}, "your desktop refused it: it failed"},
		"no app entry":                    {&fakeDesktop{nameless: 99, refusal: noName}, "your desktop does not know the companion; run: agnostic-ai companion install"},
		"no app entry on GNOME":           {&fakeDesktop{nameless: 99, code: 2, answer: saysNothing}, "your desktop does not know the companion; run: agnostic-ai companion install"},
	} {
		t.Run(name, func(t *testing.T) {
			askDesktop(t, tc.desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
				_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
				passes(time.Minute)

				told.takes(t, "the companion heard", "Ctrl+Alt+Space: "+tc.want)
			})
		})
	}
}

func TestDesktopShortcuts_WaitsUntilTheDesktopKnowsANewAppEntry(t *testing.T) {
	desktop := &fakeDesktop{nameless: 3}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(time.Minute)

		desktop.heard.takes(t, "the desktop heard", "register "+linuxAppID, "/session/1: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)")
		told.takes(t, "the companion heard", "Ctrl+Alt+Space: <nil>")
	})
}

func TestDesktopShortcuts_SaysThatTheDesktopAsksUntilThePersonAnswers(t *testing.T) {
	desktop := &fakeDesktop{thinks: 20 * time.Second}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(5 * time.Second)
		told.takes(t, "while the question is open", "Ctrl+Alt+Space: your desktop is asking you to allow it")

		passes(time.Minute)
		told.takes(t, "after the answer", "Ctrl+Alt+Space: <nil>")
	})
}

func TestDesktopShortcuts_TakesAnOpenQuestionBackForANewerOne(t *testing.T) {
	desktop := &fakeDesktop{thinks: 20 * time.Second}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(5 * time.Second)
		told.takes(t, "while the first question is open", "Ctrl+Alt+Space: "+errDesktopAsks.Error())

		_ = shortcuts.Register(openShortcut("Ctrl+Alt+J", nil))
		passes(time.Minute)

		desktop.heard.takes(t, "the desktop heard",
			"register "+linuxAppID,
			"/session/1: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)",
			"close agnostic_ai_3",
			"close 1",
			"/session/2: open-list-ctrl-alt-j = CTRL+ALT+j (Open the list)",
		)
		told.takes(t, "the companion heard", "Ctrl+Alt+J: "+errDesktopAsks.Error(), "Ctrl+Alt+J: <nil>")
	})
}

func TestDesktopShortcuts_APressRunsItsShortcut(t *testing.T) {
	desktop := &fakeDesktop{}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, _ *heardLines) {
		var ran heardLines
		press := func(what string) func() { return func() { ran.add("%s", what) } }
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", press("open")))
		_ = shortcuts.Register(sendShortcut("Ctrl+Alt+V", press("send")))
		passes(time.Minute)

		desktop.press("/session/1", "send-text-ctrl-alt-v")
		desktop.press("/session/1", "open-list-ctrl-alt-space")
		desktop.press("/session/1", "a name of another program")
		desktop.press("/session/7", "open-list-ctrl-alt-space")

		ran.takes(t, "ran", "send", "open")
	})
}

func TestDesktopShortcuts_CountsHeldKeysAsOnePress(t *testing.T) {
	desktop := &fakeDesktop{}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, _ *heardLines) {
		var ran heardLines
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", func() { ran.add("open") }))
		passes(time.Minute)
		press := func() { desktop.press("/session/1", "open-list-ctrl-alt-space") }

		press()
		for range 20 {
			passes(500 * time.Millisecond)
			press()
		}
		ran.takes(t, "held keys ran", "open")

		desktop.release("/session/1", "open-list-ctrl-alt-space")
		press()
		ran.takes(t, "the next press ran", "open")

		passes(time.Minute)
		press()
		ran.takes(t, "a press after a release the desktop left out ran", "open")
	})
}

func TestDesktopShortcuts_TellsANewPressFromARepeatByTheKeyboardsDelay(t *testing.T) {
	const delay, next, busy = 600 * time.Millisecond, 30 * time.Millisecond, time.Second
	desktop := &fakeDesktop{}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, _ *heardLines) {
		var ran heardLines
		shortcuts.keyRepeat = func() time.Duration {
			time.Sleep(busy)
			return delay
		}
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", func() { ran.add("open") }))
		passes(time.Minute)
		press := func() { desktop.press("/session/1", "open-list-ctrl-alt-space") }

		press()
		passes(busy + time.Second)
		press()
		passes(busy)
		ran.takes(t, "two presses with no release reported ran", "open", "open")

		passes(time.Second)
		press()
		passes(delay)
		press()
		for range 100 {
			passes(next)
			press()
		}
		ran.takes(t, "held keys ran", "open")

		passes(time.Second)
		press()
		passes(busy)
		ran.takes(t, "a press after held keys with no release reported ran", "open")
	})
}

func TestDesktopShortcuts_APressCanWaitUntilItsKeysAreUp(t *testing.T) {
	desktop := &fakeDesktop{}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, _ *heardLines) {
		var ran heardLines
		shortcuts.onRelease = func() bool { return true }
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", func() { ran.add("open") }))
		passes(time.Minute)
		press := func() { desktop.press("/session/1", "open-list-ctrl-alt-space") }
		release := func() { desktop.release("/session/1", "open-list-ctrl-alt-space") }

		press()
		passes(desktopRelease / 2)
		ran.takes(t, "while the keys were down")
		release()
		ran.takes(t, "once the keys were up", "open")
		passes(time.Minute)
		ran.takes(t, "later")

		press()
		passes(desktopRelease * 2)
		ran.takes(t, "with no release reported", "open")
		release()
		ran.takes(t, "after a late release")
	})
}

func TestDesktopShortcuts_APressShowsThatTheKeysWork(t *testing.T) {
	desktop := &fakeDesktop{answer: gives("")}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", func() {}))
		passes(time.Minute)
		told.takes(t, "before the person set the keys", "Ctrl+Alt+Space: "+errDesktopLeaves.Error())

		desktop.press("/session/1", "open-list-ctrl-alt-space")

		told.takes(t, "after a press", "Ctrl+Alt+Space: <nil>")
	})
}

func TestDesktopShortcuts_AsksAgainWhenTheDesktopsServiceStartsAgain(t *testing.T) {
	desktop := &fakeDesktop{thinks: 20 * time.Second}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(desktopSettle)
		desktop.owner("", ":1.5")
		desktop.thinks = 0
		desktop.heard.takes(t, "after the question started it", "register "+linuxAppID, "/session/1: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)")
		told.takes(t, "the companion first heard", "Ctrl+Alt+Space: "+errDesktopAsks.Error(), "Ctrl+Alt+Space: <nil>")

		desktop.owner(":1.5", "")
		desktop.heard.takes(t, "while it is gone")

		desktop.owner("", ":1.9")
		desktop.heard.takes(t, "after it started again", "register "+linuxAppID, "/session/2: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)")
		told.takes(t, "the companion heard", "Ctrl+Alt+Space: <nil>")

		desktop.owner(":1.9", ":1.12")
		desktop.heard.takes(t, "after another took its place", "register "+linuxAppID, "/session/3: open-list-ctrl-alt-space = CTRL+ALT+space (Open the list)")
	})
}

func TestDesktopShortcuts_AsksAgainWhenAMissingServiceStarts(t *testing.T) {
	desktop := &fakeDesktop{refusal: errNoSuchService}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(time.Minute)
		told.takes(t, "without the service", "Ctrl+Alt+Space: "+errDesktopHasNone.Error())
		desktop.refusal = nil

		desktop.owner("", ":1.5")

		told.takes(t, "after it started", "Ctrl+Alt+Space: <nil>")
	})
}

func TestDesktopShortcuts_AsksAgainWhenTheServiceStartsAgainBeforeTheAnswer(t *testing.T) {
	desktop := &fakeDesktop{thinks: 20 * time.Second}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(5 * time.Second)

		desktop.owner(":1.5", ":1.9")

		told.takes(t, "the companion heard", "Ctrl+Alt+Space: "+errDesktopAsks.Error(), "Ctrl+Alt+Space: "+errDesktopAsks.Error(), "Ctrl+Alt+Space: <nil>")
	})
}

func TestDesktopShortcuts_HearsOfChangesInTheDesktopsSettings(t *testing.T) {
	desktop := &fakeDesktop{}
	askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(time.Minute)
		told.takes(t, "at first", "Ctrl+Alt+Space: <nil>")

		desktop.signal("ShortcutsChanged", "/session/1", holding(""))
		told.takes(t, "after the keys were removed", "Ctrl+Alt+Space: "+errDesktopNoKeys.Error())

		desktop.signal("ShortcutsChanged", "/session/1", holding("Super+K", "open-list-ctrl-alt-space"))
		told.takes(t, "after new keys", "Ctrl+Alt+Space: <nil>")

		desktop.signal("ShortcutsChanged", "/session/7", holding(""))
		told.takes(t, "after a change in another session")
	})
}

func TestDesktopShortcuts_SaysWhenItCannotReachTheDesktop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var told error
		shortcuts := newDesktopShortcuts(func() (sessionBus, error) { return nil, errors.New("no session bus") }, func(_ string, problem error) { told = problem })

		_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
		passes(time.Minute)

		if told == nil || !strings.HasSuffix(told.Error(), "no session bus") {
			t.Errorf("told %v", told)
		}
	})
}

func TestDesktopShortcuts_OnPlasma(t *testing.T) {
	const name = "open-list-ctrl-alt-space"
	question := "/session/1: " + name + " = CTRL+ALT+space (Open the list)"
	for what, tc := range map[string]struct {
		plasma *fakePlasma
		heard  []string
		want   string
	}{
		"stored keys that work bring no new question": {
			plasma: &fakePlasma{stored: map[string]bool{name: true}, active: true},
			want:   "<nil>",
		},
		"stored without keys brings no new question either": {
			plasma: &fakePlasma{stored: map[string]bool{name: false}, active: true},
			want:   errDesktopNoKeys.Error(),
		},
		"stored keys that do not work yet": {
			plasma: &fakePlasma{stored: map[string]bool{name: true}},
			heard:  []string{question},
			want:   "<nil>",
		},
		"only another name is stored": {
			plasma: &fakePlasma{stored: map[string]bool{"open-list-ctrl-alt-j": true}, active: true},
			heard:  []string{question},
			want:   errDesktopNoKeys.Error(),
		},
		"another app holds the keys, whatever the answer says": {
			plasma: &fakePlasma{stored: map[string]bool{name: false}},
			heard:  []string{question},
			want:   errDesktopNoKeys.Error(),
		},
		"only what the companion itself left is removed": {
			plasma: &fakePlasma{stored: map[string]bool{name: true}, others: [][]string{
				{"org.kde.konsole", "0", "Konsole", "Alt+Ctrl+SPACE"},
				{"org.kde.konsole", "1", "Konsole", "Alt+Ctrl+V"},
				{"org.kde.konsole", "new-tab", "Konsole", "Ctrl+Alt+Space"},
				{"kwin", "2", "KWin", "Overview"},
			}},
			heard: []string{"unregister org.kde.konsole 0", question},
			want:  "<nil>",
		},
		"a component this empties is gone before the question opens System Settings": {
			plasma: &fakePlasma{stored: map[string]bool{name: true}, others: [][]string{
				{"token_wails_session_1", "0", "token_wails_session_1", "Alt+Ctrl+SPACE"},
			}},
			heard: []string{"unregister token_wails_session_1 0", "dropped token_wails_session_1", question},
			want:  "<nil>",
		},
		"a component Plasma leaves is not waited for": {
			plasma: &fakePlasma{keeps: true, stored: map[string]bool{name: true}, others: [][]string{
				{"token_wails_session_1", "0", "token_wails_session_1", "Alt+Ctrl+SPACE"},
			}},
			heard: []string{"unregister token_wails_session_1 0", question},
			want:  "<nil>",
		},
	} {
		t.Run(what, func(t *testing.T) {
			desktop := &fakeDesktop{plasma: tc.plasma}
			askDesktop(t, desktop, func(shortcuts *desktopShortcuts, told *heardLines) {
				_ = shortcuts.Register(openShortcut("Ctrl+Alt+Space", nil))
				passes(time.Minute)

				desktop.heard.takes(t, "the desktop heard", append([]string{"register " + linuxAppID}, tc.heard...)...)
				told.takes(t, "the companion heard", "Ctrl+Alt+Space: "+tc.want)
			})
		})
	}
}
