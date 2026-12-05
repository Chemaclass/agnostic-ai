//go:build e2elive

// The companion's shell, inbox and server as main builds them, minus the
// Wails windows, serving s.routes on plain HTTP for make companion-e2e-live.
// init takes over before main. dev/live/run.sh builds and starts it.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed dev/runtime-shim.js
var runtimeShim []byte

var isolatedEnv = []string{"HOME", "AGNOSTIC_AI_HOME", "XDG_CONFIG_HOME", "TMPDIR"}

// The tool folder variables the CLI honors; env.sh unsets them.
var optionalIsolatedEnv = []string{
	"CLAUDE_CONFIG_DIR", "CLAUDE_PROJECT_DIR", "CODEX_HOME", "GROK_HOME", "KIMI_CODE_HOME", "VIBE_HOME",
	"PI_CODING_AGENT_DIR", "CURSOR_CONFIG_DIR", "QWEN_HOME", "GEMINI_CLI_HOME", "QODER_CONFIG_DIR",
	"COPILOT_HOME", "CLINE_DIR", "JUNIE_HOME", "KIRO_HOME", "OPENHANDS_PERSISTENCE_DIR", "GOOSE_PATH_ROOT",
}

// requireIsolation refuses to start unless E2ELIVE_ROOT is a run folder
// that run.sh made and every folder the companion and the tools it starts
// write to sits under it.
func requireIsolation() error {
	root := os.Getenv("E2ELIVE_ROOT")
	if root == "" || !filepath.IsAbs(root) {
		return fmt.Errorf("E2ELIVE_ROOT must be an absolute path, got %q", root)
	}
	root = filepath.Clean(root)
	if _, err := os.Stat(filepath.Join(root, ".companion-live")); err != nil {
		return fmt.Errorf("%s is not a run folder made by run.sh: %w", root, err)
	}
	if account, err := user.Current(); err == nil {
		if relative, err := filepath.Rel(root, account.HomeDir); err == nil && !strings.HasPrefix(relative, "..") {
			return fmt.Errorf("E2ELIVE_ROOT %s holds the real home %s", root, account.HomeDir)
		}
	}
	if binary := os.Getenv("AGNOSTIC_AI_BIN"); !filepath.IsAbs(binary) {
		return fmt.Errorf("AGNOSTIC_AI_BIN must name the CLI under test by an absolute path, got %q", binary)
	}
	check := func(name string, optional bool) error {
		value := os.Getenv(name)
		if value == "" && optional {
			return nil
		}
		path := filepath.Clean(value)
		if value == "" || !filepath.IsAbs(path) || path == root || !strings.HasPrefix(path, root+string(filepath.Separator)) {
			return fmt.Errorf("%s=%q is not under %s", name, value, root)
		}
		return nil
	}
	for _, name := range isolatedEnv {
		if err := check(name, false); err != nil {
			return err
		}
	}
	for _, name := range optionalIsolatedEnv {
		if err := check(name, true); err != nil {
			return err
		}
	}
	return nil
}

// liveEvents fans the shell's events out to every page over /dev/events,
// in the shape companion/dev/runtime-shim.js reads.
type liveEvents struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
	logf *os.File
}

func (e *liveEvents) emit(name string, data any) {
	raw, err := json.Marshal(map[string]any{"name": name, "data": data})
	if err != nil {
		log.Printf("e2elive: event %s: %v", name, err)
		return
	}
	if e.logf != nil {
		_, _ = fmt.Fprintf(e.logf, "%s %s\n", time.Now().Format(time.RFC3339Nano), raw)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for sub := range e.subs {
		select {
		case sub <- raw:
		default:
		}
	}
}

func (e *liveEvents) serve(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	sub := make(chan []byte, 64)
	e.mu.Lock()
	e.subs[sub] = struct{}{}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.subs, sub)
		e.mu.Unlock()
	}()
	_, _ = fmt.Fprint(w, ": open\n\n")
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case raw := <-sub:
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			flusher.Flush()
		}
	}
}

// liveWindow stands in for a Wails window: it keeps place, size and
// visibility, and sends its events to the pages.
type liveWindow struct {
	application.Window
	name    string
	events  *liveEvents
	mu      sync.Mutex
	visible bool
	focused bool
	x, y    int
	w, h    int
}

func (w *liveWindow) Hide() application.Window {
	w.mu.Lock()
	w.visible, w.focused = false, false
	w.mu.Unlock()
	log.Printf("e2elive: window %s hide", w.name)
	return w
}

func (w *liveWindow) Show() application.Window {
	w.mu.Lock()
	w.visible = true
	w.mu.Unlock()
	log.Printf("e2elive: window %s show", w.name)
	return w
}

func (w *liveWindow) IsVisible() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.visible }
func (w *liveWindow) Focus()          { w.mu.Lock(); w.focused = true; w.mu.Unlock() }
func (w *liveWindow) IsFocused() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.focused }
func (w *liveWindow) Position() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.x, w.y
}
func (w *liveWindow) SetPosition(x, y int) { w.mu.Lock(); w.x, w.y = x, y; w.mu.Unlock() }
func (w *liveWindow) Size() (int, int)     { w.mu.Lock(); defer w.mu.Unlock(); return w.w, w.h }
func (w *liveWindow) SetSize(width, height int) application.Window {
	w.mu.Lock()
	w.w, w.h = width, height
	w.mu.Unlock()
	return w
}
func (w *liveWindow) GetScreen() (*application.Screen, error) { return liveScreen(), nil }
func (w *liveWindow) NativeWindow() unsafe.Pointer            { return nil }
func (w *liveWindow) EmitEvent(name string, data ...any) bool {
	var payload any
	if len(data) == 1 {
		payload = data[0]
	} else if len(data) > 1 {
		payload = data
	}
	w.events.emit(name, payload)
	return true
}

func liveScreen() *application.Screen {
	return &application.Screen{IsPrimary: true, WorkArea: application.Rect{Width: 1440, Height: 900}, Bounds: application.Rect{Width: 1440, Height: 900}}
}

// liveShortcuts records the keys instead of taking them from the system.
type liveShortcuts struct{}

func (liveShortcuts) Register(keys string, _ func()) error {
	log.Printf("e2elive: shortcut register %s (stub)", keys)
	return nil
}
func (liveShortcuts) Unregister(keys string) error {
	log.Printf("e2elive: shortcut unregister %s (stub)", keys)
	return nil
}

// liveLogin keeps start at login in memory instead of the system's login items.
type liveLogin struct {
	mu sync.Mutex
	on bool
}

func (l *liveLogin) Enable() error  { l.mu.Lock(); l.on = true; l.mu.Unlock(); return nil }
func (l *liveLogin) Disable() error { l.mu.Lock(); l.on = false; l.mu.Unlock(); return nil }
func (l *liveLogin) IsEnabled() (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.on, nil
}

// appendLine adds one line to the file at path, for the specs to read.
func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("e2elive: %s: %v", path, err)
		return
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		log.Printf("e2elive: %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		log.Printf("e2elive: %s: %v", path, err)
	}
}

// liveRecord appends one JSON line per stubbed native effect, such as a
// page the companion would open, for the specs to read.
func liveRecord(kind, value string) {
	path := os.Getenv("E2ELIVE_RECORD")
	if path == "" {
		return
	}
	raw, _ := json.Marshal(map[string]string{"kind": kind, "value": value, "at": time.Now().Format(time.RFC3339Nano)})
	appendLine(path, string(raw))
}

// recordPID lists a process this run started, with a word of its command
// line, so stop.sh can stop it if the harness cannot.
func recordPID(pid int, match string) {
	if path := os.Getenv("E2ELIVE_PIDS"); path != "" {
		appendLine(path, fmt.Sprintf("%d %s", pid, match))
	}
}

func init() {
	if os.Getenv("E2ELIVE_OFF") != "" {
		return
	}
	if err := requireIsolation(); err != nil {
		log.Fatalf("e2elive: refusing to start: %v", err)
	}
	runLiveHarness()
	os.Exit(0)
}

func runLiveHarness() {
	addr := os.Getenv("E2ELIVE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:4340"
	}
	path, err := settingsPath()
	if err != nil {
		log.Fatal(err)
	}
	saved, err := readSettings(path)
	if _, unreadable := errors.AsType[*unreadableSettings](err); unreadable {
		if saved, err = loadSettings(path); err != nil {
			log.Fatal(err)
		}
	} else if err != nil {
		log.Fatal(err)
	}
	pages, err := fs.Sub(embedded, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	events := &liveEvents{subs: map[chan []byte]struct{}{}}
	if p := os.Getenv("E2ELIVE_EVENTS"); p != "" {
		if events.logf, err = os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil {
			log.Fatal(err)
		}
	}

	s := &shell{settingsPath: path, settings: saved, server: newServer()}
	s.inbox = newInbox(s.server, version, func() {
		events.emit(eventInbox, s.inbox.version())
		s.listRead(s.inbox.held())
	})
	s.tell = func(looks appearance) { events.emit(eventAppearance, looks) }
	in := s.inbox
	var clip struct {
		sync.Mutex
		text string
	}
	in.readClipboard = func() string { clip.Lock(); defer clip.Unlock(); return clip.text }
	in.readClipboardHTML = func() string { return "" }
	in.writeClipboard = func(_ context.Context, text string) bool {
		clip.Lock()
		clip.text = text
		clip.Unlock()
		liveRecord("clipboard", text)
		return true
	}
	stop := make(chan struct{})
	var stopOnce sync.Once
	s.end = func() { stopOnce.Do(func() { close(stop) }) }
	s.screens = func() []*application.Screen { return []*application.Screen{liveScreen()} }
	s.shortcuts = liveShortcuts{}
	s.login = &liveLogin{}
	s.tellPreferences = func(prefs preferences) { events.emit(eventPreferences, prefs) }
	s.tellUpdate = func(status updateStatus) { events.emit(eventUpdate, status) }
	s.tellKeptShells = func(kept []keptShell) { events.emit(eventKeptShells, kept) }
	s.openPage = func(page string) error {
		log.Printf("e2elive: open page %s (stub, no browser)", page)
		liveRecord("openPage", page)
		return nil
	}
	s.appCommands = s.ownAppCommands()
	if s.appCommands != nil {
		s.appCommands.inform = func(title, message string) {
			log.Printf("e2elive: dialog %q: %s (stub)", title, message)
			liveRecord("dialog", title+": "+message)
		}
	} else {
		log.Print("e2elive: no update entry (no agnostic-ai command found)")
	}
	side := saved.bubbleSide()
	s.bubble = &liveWindow{name: "bubble", events: events, visible: true, w: side, h: side}
	s.panel = &liveWindow{name: "panel", events: events, w: panelWidth, h: panelHeight}
	s.placeBubble(saved.Bubble)
	s.bubblePressed = func() bool { return false }

	routes := s.routes(in, pages)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /wails/runtime.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write(runtimeShim)
	})
	mux.HandleFunc("GET /dev/events", events.serve)
	mux.HandleFunc("POST /dev/emit", func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			Name string `json:"name"`
			Data any    `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil || asked.Name == "" {
			http.Error(w, "send {name, data}", http.StatusBadRequest)
			return
		}
		events.emit(asked.Name, asked.Data)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /dev/state", func(w http.ResponseWriter, _ *http.Request) {
		s.server.mu.Lock()
		state := map[string]any{"base": s.server.base, "failedStarts": s.server.failedStarts}
		if s.server.process != nil && s.server.process.Process != nil {
			state["serverPid"] = s.server.process.Process.Pid
		}
		if s.server.startProblem != nil {
			state["startProblem"] = s.server.startProblem.Error()
		}
		s.server.mu.Unlock()
		state["panelVisible"] = s.panel.IsVisible()
		state["bubbleVisible"] = s.bubble.IsVisible()
		state["presence"] = string(s.presenceNow())
		state["harnessPid"] = os.Getpid()
		writeJSON(w, http.StatusOK, state)
	})
	// The dashboard runs `agnostic-ai view --global` as the app does, but
	// records the address it would open instead of opening a browser, and
	// stops the view it started.
	mux.HandleFunc("POST /api/dashboard", func(w http.ResponseWriter, r *http.Request) {
		binary, err := findBinary()
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), serverStartWait)
			defer cancel()
			err = matchesCompanion(ctx, binary)
			if err == nil {
				view := exec.Command(binary, "view", "--global")
				view.Env = append(os.Environ(), "AGNOSTIC_AI_COMPANION_VIEW=1")
				err = openDashboard(ctx, view, func(target string) error {
					log.Printf("e2elive: dashboard would open %s (stub)", target)
					liveRecord("dashboard", target)
					return nil
				})
				if view.Process != nil {
					liveRecord("dashboardPid", strconv.Itoa(view.Process.Pid))
					recordPID(view.Process.Pid, binary+" view --global")
					go func() {
						time.Sleep(3 * time.Second)
						_ = view.Process.Signal(syscall.SIGTERM)
					}()
				}
			}
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError{Error: err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/", routes)

	bound, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	listener := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := listener.Serve(bound); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	log.Printf("e2elive: serving the companion pages at http://%s/panel.html (pid %d, settings %s)", addr, os.Getpid(), path)

	s.registerShortcuts()
	in.start()
	s.armKeptWake()
	updateContext, stopUpdates := context.WithCancel(context.Background())
	go s.appCommands.watchUpdates(updateContext)
	go s.watchSettings(updateContext)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-signals:
		log.Print("e2elive: signal, stopping")
		s.removeState()
	case <-stop:
		log.Print("e2elive: quit asked, stopping")
	}
	stopUpdates()
	s.restBriefly()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = listener.Shutdown(ctx)
}
