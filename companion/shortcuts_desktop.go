package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// linuxAppID names the companion to a Linux desktop. agnostic-ai companion
// install writes an app entry of this name.
const linuxAppID = "org.wails.agnostic-ai_companion"

// The desktop portal: the service that gives an app what it cannot take
// itself on Wayland.
const (
	portalName      = "org.freedesktop.portal.Desktop"
	portalPath      = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalShortcuts = "org.freedesktop.portal.GlobalShortcuts"
	portalRequest   = "org.freedesktop.portal.Request"
	portalSession   = "org.freedesktop.portal.Session"
	portalRegistry  = "org.freedesktop.host.portal.Registry"
	busName         = "org.freedesktop.DBus"
)

const (
	// desktopSettle gathers the shortcuts wanted at start, so the person is asked once.
	desktopSettle = 150 * time.Millisecond
	// desktopPatience is how long an answer may take before the menus say
	// that the desktop is asking.
	desktopPatience = time.Second
	// The desktop takes a moment to see a new app entry or drop an old one.
	desktopTries = 15
	desktopPause = 200 * time.Millisecond
	// desktopRepeat is the longest time between two signals of held keys,
	// when the keyboard's own delay is not known.
	desktopRepeat = 2 * time.Second
	// desktopLate is how much later than the key a signal may come.
	desktopLate = 250 * time.Millisecond
	// desktopRelease is how long a press waits for its keys to come up. GNOME
	// reports no release when Ctrl or Alt comes up first.
	desktopRelease = 300 * time.Millisecond
)

var (
	errDesktopAsks    = errors.New("your desktop is asking you to allow it")
	errDesktopRefused = errors.New("your desktop did not allow it; choose the keys again to be asked again")
	errDesktopNoKeys  = errors.New("your desktop does not give the companion these keys; choose others")
	errDesktopLeaves  = errors.New("your desktop leaves the keys to you; set them in its settings")
	errDesktopHasNone = errors.New("your desktop gives apps no shortcuts")
	errDesktopUnknown = errors.New("your desktop does not know the companion; run: agnostic-ai companion install")
)

// sessionBus is what the shortcuts need of a D-Bus connection.
type sessionBus interface {
	Names() []string
	Object(dest string, path dbus.ObjectPath) dbus.BusObject
	Signal(chan<- *dbus.Signal)
	AddMatchSignal(...dbus.MatchOption) error
	Connected() bool
	Close() error
}

// desktopShortcuts asks the desktop for global shortcuts: on Wayland no
// app can take keys itself. The desktop asks the person, may hold other
// keys than the ones wanted, and keeps the answer under the app's name
// and the shortcut's.
type desktopShortcuts struct {
	connect func() (sessionBus, error)
	// answered hears whether keys work: nil, or why they do not.
	answered func(keys string, problem error)
	// onRelease says that a press counts once its keys are up. GNOME hides
	// that release from XWayland: a window that has the keys by then would
	// miss the next press of the same key.
	onRelease func() bool
	// keyRepeat is how long a held key takes until it repeats, 0 when unknown.
	keyRepeat func() time.Duration

	mu sync.Mutex
	// wanted holds one shortcut per action.
	wanted []globalShortcut
	// stop ends the question that is open; ended closes once it did.
	stop  context.CancelFunc
	ended chan struct{}
	// session is where the desktop reports what happens to held.
	session dbus.ObjectPath
	held    []globalShortcut
	// waiting takes the answers to requests, by request.
	waiting map[dbus.ObjectPath]chan portalAnswer

	// The rest belongs to the question that is open.
	bus      sessionBus
	requests int
	// introduced says that the desktop heard the companion's name, once
	// per connection. unknown says that it found no app of that name.
	introduced, unknown bool
}

type portalAnswer struct {
	code    uint32
	results map[string]dbus.Variant
}

// portalShortcut is a shortcut as the portal writes it.
type portalShortcut struct {
	Name    string
	Details map[string]dbus.Variant
}

func newDesktopShortcuts(connect func() (sessionBus, error), answered func(keys string, problem error)) *desktopShortcuts {
	return &desktopShortcuts{
		connect: connect, answered: answered,
		onRelease: func() bool { return false }, keyRepeat: func() time.Duration { return 0 },
		waiting: map[dbus.ObjectPath]chan portalAnswer{},
	}
}

var _ shortcuts = (*desktopShortcuts)(nil)

// Register asks the desktop for shortcut, in place of the one its action
// had. The answer comes later, through answered.
func (d *desktopShortcuts) Register(shortcut globalShortcut) error {
	d.want(func(one globalShortcut) bool { return one.action == shortcut.action }, shortcut)
	return nil
}

func (d *desktopShortcuts) Unregister(keys string) error {
	d.want(func(one globalShortcut) bool { return one.keys == keys })
	return nil
}

// want replaces what is wanted and asks for it.
func (d *desktopShortcuts) want(replaced func(globalShortcut) bool, shortcut ...globalShortcut) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(shortcut) == 0 && !slices.ContainsFunc(d.wanted, replaced) {
		return
	}
	d.wanted = append(slices.DeleteFunc(d.wanted, replaced), shortcut...)
	d.askLocked()
}

// askAgain asks a portal that started and has not heard of the companion,
// on a new connection.
func (d *desktopShortcuts) askAgain(bus sessionBus) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stop()
	_ = bus.Close()
	d.session, d.held = "", nil
	d.askLocked()
}

// asking reports whether a question is open.
func (d *desktopShortcuts) asking() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	select {
	case <-d.ended:
		return false
	default:
		return true
	}
}

// askLocked asks for all that is wanted in one question, in place of the
// one that is open. The caller holds mu.
func (d *desktopShortcuts) askLocked() {
	if d.stop != nil {
		d.stop()
	}
	ctx, stop := context.WithCancel(context.Background())
	before, ended := d.ended, make(chan struct{})
	d.stop, d.ended = stop, ended
	wanted := slices.Clone(d.wanted)
	go func() {
		defer close(ended)
		defer stop()
		if before != nil {
			<-before
		}
		select {
		case <-ctx.Done():
		case <-time.After(desktopSettle):
			d.ask(ctx, wanted)
		}
	}()
}

// ask puts wanted to the desktop and tells what came of each, unless a
// newer question took its place.
func (d *desktopShortcuts) ask(ctx context.Context, wanted []globalShortcut) {
	tell := func(problem func(globalShortcut) error) {
		for _, one := range wanted {
			if ctx.Err() == nil {
				d.answered(one.keys, problem(one))
			}
		}
	}
	bus, err := d.connected()
	if err != nil {
		tell(func(globalShortcut) error { return err })
		return
	}
	d.leaveSession(bus)
	if len(wanted) == 0 {
		return
	}
	d.introduce(ctx, bus)
	answer := make(chan func(globalShortcut) error, 1)
	go func() {
		given, err := d.bind(ctx, bus, wanted)
		if err != nil && d.unknown && !errors.Is(err, errDesktopHasNone) {
			err = errDesktopUnknown
		}
		answer <- func(one globalShortcut) error {
			if err != nil {
				return err
			}
			return given.problem(one)
		}
	}()
	select {
	case problem := <-answer:
		tell(problem)
	case <-time.After(desktopPatience):
		tell(func(globalShortcut) error { return errDesktopAsks })
		tell(<-answer)
	}
}

// bind asks for wanted in a new session, since a desktop takes one list
// per session.
func (d *desktopShortcuts) bind(ctx context.Context, bus sessionBus, wanted []globalShortcut) (givenShortcuts, error) {
	opened, err := d.request(ctx, bus, "CreateSession", map[string]dbus.Variant{"session_handle_token": dbus.MakeVariant(d.token())})
	if err != nil {
		return nil, err
	}
	handle, _ := opened["session_handle"].Value().(string)
	if handle == "" {
		return nil, fmt.Errorf("%w: it opened no session", errDesktopRefused)
	}
	session := dbus.ObjectPath(handle)
	d.mu.Lock()
	d.session, d.held = session, wanted
	d.mu.Unlock()

	kde := plasma{bus: bus}
	if kde.active() {
		if stored, err := d.request(ctx, bus, "ListShortcuts", map[string]dbus.Variant{}, session); err == nil {
			if given := shortcutsGiven(stored); given.knows(wanted) {
				return kde.correct(given, wanted), nil
			}
		}
	}
	kde.forgetNumbered(wanted)
	asked := make([]portalShortcut, 0, len(wanted))
	for _, one := range wanted {
		asked = append(asked, portalShortcut{Name: one.name(), Details: map[string]dbus.Variant{
			"description":       dbus.MakeVariant(one.text),
			"preferred_trigger": dbus.MakeVariant(desktopTrigger(one.keys)),
		}})
	}
	results, err := d.request(ctx, bus, "BindShortcuts", map[string]dbus.Variant{}, session, asked, "")
	if err != nil {
		return nil, err
	}
	return kde.correct(shortcutsGiven(results), wanted), nil
}

// connected returns the connection every question uses, since the
// desktop ends a session with the connection that opened it.
func (d *desktopShortcuts) connected() (sessionBus, error) {
	if d.bus != nil && d.bus.Connected() {
		return d.bus, nil
	}
	bus, err := d.connect()
	if err != nil {
		return nil, fmt.Errorf("reach your desktop: %w", err)
	}
	for _, signal := range [][]dbus.MatchOption{
		{dbus.WithMatchInterface(portalRequest), dbus.WithMatchMember("Response")},
		{dbus.WithMatchInterface(portalShortcuts), dbus.WithMatchMember("Activated")},
		{dbus.WithMatchInterface(portalShortcuts), dbus.WithMatchMember("Deactivated")},
		{dbus.WithMatchInterface(portalShortcuts), dbus.WithMatchMember("ShortcutsChanged")},
		{dbus.WithMatchInterface(busName), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, portalName)},
	} {
		if err := bus.AddMatchSignal(signal...); err != nil {
			_ = bus.Close()
			return nil, fmt.Errorf("listen to your desktop: %w", err)
		}
	}
	signals := make(chan *dbus.Signal, 16)
	bus.Signal(signals)
	go d.listen(bus, signals)
	d.bus, d.introduced, d.unknown = bus, false, false
	return bus, nil
}

// introduce tells the desktop which app asks, which has to come before
// every other portal call. A portal without this call takes the name from
// how the companion was started.
func (d *desktopShortcuts) introduce(ctx context.Context, bus sessionBus) {
	if d.introduced {
		return
	}
	for range desktopTries {
		err := bus.Object(portalName, portalPath).Call(portalRegistry+".Register", 0, linuxAppID, map[string]dbus.Variant{}).Err
		if err == nil || errors.Is(desktopProblem(err), errDesktopHasNone) {
			d.introduced = true
			return
		}
		time.Sleep(desktopPause)
		if ctx.Err() != nil {
			return
		}
	}
	d.introduced, d.unknown = true, true
}

func (d *desktopShortcuts) leaveSession(bus sessionBus) {
	d.mu.Lock()
	session := d.session
	d.session, d.held = "", nil
	d.mu.Unlock()
	if session != "" {
		_ = bus.Object(portalName, session).Call(portalSession+".Close", 0).Err
	}
}

// token names a request or a session of this connection.
func (d *desktopShortcuts) token() string {
	d.requests++
	return fmt.Sprintf("agnostic_ai_%d", d.requests)
}

// request calls method, which the desktop answers later with a signal.
// Ending ctx takes the question back.
func (d *desktopShortcuts) request(ctx context.Context, bus sessionBus, method string, options map[string]dbus.Variant, args ...any) (map[string]dbus.Variant, error) {
	token := d.token()
	options["handle_token"] = dbus.MakeVariant(token)
	sender := strings.ReplaceAll(strings.TrimPrefix(bus.Names()[0], ":"), ".", "_")
	handle := portalPath + dbus.ObjectPath("/request/"+sender+"/"+token)
	answer := make(chan portalAnswer, 1)
	d.mu.Lock()
	d.waiting[handle] = answer
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.waiting, handle)
		d.mu.Unlock()
	}()
	if err := bus.Object(portalName, portalPath).CallWithContext(ctx, portalShortcuts+"."+method, 0, append(args, options)...).Err; err != nil {
		return nil, desktopProblem(err)
	}
	select {
	case got := <-answer:
		// GNOME 48 sends any code with the shortcuts it gave, so what the
		// answer holds decides.
		if got.code != 0 && len(got.results) == 0 {
			return nil, errDesktopRefused
		}
		return got.results, nil
	case <-ctx.Done():
		_ = bus.Object(portalName, handle).Call(portalRequest+".Close", 0).Err
		return nil, ctx.Err()
	}
}

func (d *desktopShortcuts) listen(bus sessionBus, signals <-chan *dbus.Signal) {
	ran := false
	down := map[string]heldKeys{}
	released := map[string]func(){}
	for signal := range signals {
		switch signal.Name {
		case portalRequest + ".Response":
			var got portalAnswer
			if dbus.Store(signal.Body, &got.code, &got.results) != nil {
				continue
			}
			d.mu.Lock()
			answer := d.waiting[signal.Path]
			delete(d.waiting, signal.Path)
			d.mu.Unlock()
			if answer != nil {
				answer <- got
			}
		case portalShortcuts + ".Activated", portalShortcuts + ".Deactivated":
			var session dbus.ObjectPath
			var name string
			if len(signal.Body) < 2 || dbus.Store(signal.Body[:2], &session, &name) != nil {
				continue
			}
			if signal.Name == portalShortcuts+".Deactivated" {
				delete(down, name)
				if press := released[name]; press != nil {
					go press()
					delete(released, name)
				}
				continue
			}
			// GNOME sends a held press again and again.
			if keys := down[name]; time.Since(keys.seen) < keys.repeat {
				down[name] = heldKeys{seen: time.Now(), repeat: keys.repeat}
				continue
			}
			repeat, atRelease := d.longestRepeat(), d.onRelease()
			// Signals wait while a busy main thread answers these two.
			down[name] = heldKeys{seen: time.Now(), repeat: repeat}
			for _, one := range d.heldIn(session) {
				if one.name() != name {
					continue
				}
				if atRelease {
					released[name] = sync.OnceFunc(one.pressed)
					time.AfterFunc(desktopRelease, released[name])
				} else {
					go one.pressed()
				}
				d.answered(one.keys, nil)
			}
		case portalShortcuts + ".ShortcutsChanged":
			var session dbus.ObjectPath
			var shortcuts []portalShortcut
			if dbus.Store(signal.Body, &session, &shortcuts) != nil {
				continue
			}
			held := d.heldIn(session)
			given := plasma{bus: bus}.correct(givenKeys(shortcuts), held)
			for _, one := range held {
				d.answered(one.keys, given.problem(one))
			}
		case busName + ".NameOwnerChanged":
			var name, before, now string
			if dbus.Store(signal.Body, &name, &before, &now) != nil {
				continue
			}
			ran = ran || before != ""
			// The question that is open can be what starts the service.
			if now != "" && (ran || !d.asking()) {
				d.askAgain(bus)
				return
			}
		}
	}
}

// heldKeys are keys that nothing says are up again. A signal within repeat of
// the last one comes from the same press.
type heldKeys struct {
	seen   time.Time
	repeat time.Duration
}

func (d *desktopShortcuts) longestRepeat() time.Duration {
	if delay := d.keyRepeat(); delay > 0 {
		return delay + desktopLate
	}
	return desktopRepeat
}

// heldIn returns the shortcuts of session, none once a newer one took its place.
func (d *desktopShortcuts) heldIn(session dbus.ObjectPath) []globalShortcut {
	d.mu.Lock()
	defer d.mu.Unlock()
	if session != d.session {
		return nil
	}
	return d.held
}

// desktopProblem says why the desktop took no question.
func desktopProblem(err error) error {
	if refusal, ok := errors.AsType[dbus.Error](err); ok {
		switch refusal.Name {
		case "org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.UnknownInterface",
			"org.freedesktop.DBus.Error.UnknownMethod", "org.freedesktop.DBus.Error.UnknownObject":
			return errDesktopHasNone
		}
	}
	return fmt.Errorf("your desktop refused it: %w", err)
}

// givenShortcuts say what became of the shortcuts the desktop knows, by
// name: nil for one that works. They are nil when the desktop did not say.
type givenShortcuts map[string]error

func shortcutsGiven(results map[string]dbus.Variant) givenShortcuts {
	var shortcuts []portalShortcut
	if listed, ok := results["shortcuts"]; !ok || listed.Store(&shortcuts) != nil {
		return nil
	}
	return givenKeys(shortcuts)
}

// givenKeys tells no keys from keys the desktop does not name: Hyprland
// sends an empty text for every shortcut, bound or not.
func givenKeys(shortcuts []portalShortcut) givenShortcuts {
	given := givenShortcuts{}
	for _, one := range shortcuts {
		switch keys, named := one.Details["trigger_description"].Value().(string); {
		case !named:
			given[one.Name] = errDesktopNoKeys
		case keys == "":
			given[one.Name] = errDesktopLeaves
		default:
			given[one.Name] = nil
		}
	}
	return given
}

func (g givenShortcuts) knows(wanted []globalShortcut) bool {
	return !slices.ContainsFunc(wanted, func(one globalShortcut) bool {
		_, known := g[one.name()]
		return !known
	})
}

func (g givenShortcuts) problem(wanted globalShortcut) error {
	problem, known := g[wanted.name()]
	if g != nil && !known {
		return errDesktopNoKeys
	}
	return problem
}

// name is what the desktop keeps the person's answer under. It holds the
// keys: a desktop keeps the first keys of a name it knows, so new keys
// need a new name.
func (g globalShortcut) name() string {
	return g.action + "-" + strings.ToLower(strings.ReplaceAll(g.keys, "+", "-"))
}

// desktopKeys are the names of keys and modifiers that differ from the
// ones in the settings.
var desktopKeys = map[string]string{
	"Ctrl": "CTRL", "Alt": "ALT", "Shift": "SHIFT", "Super": "LOGO", "Cmd": "LOGO",
	"Space": "space", "Enter": "Return", "Backspace": "BackSpace",
}

// desktopTrigger writes keys such as "Ctrl+Alt+Space" as the desktop
// reads them: "CTRL+ALT+space".
func desktopTrigger(keys string) string {
	parts := strings.Split(keys, "+")
	for i, part := range parts {
		if name, ok := desktopKeys[part]; ok {
			parts[i] = name
		} else if len(part) == 1 {
			parts[i] = strings.ToLower(part)
		}
	}
	return strings.Join(parts, "+")
}
