package authority

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Loader reads the configuration and specs. The handler calls it on
// every request, so an edited spec shows on the next refresh.
type Loader func() (*config.Config, spec.Bundle, error)

// HandlerOptions configures NewHandler.
type HandlerOptions struct {
	// Root is the project root, as Options.Root.
	Root string
	// UIDir, when set, serves the built client from this directory for
	// paths outside /api. Client routes fall back to index.html; missing
	// assets return 404.
	UIDir string
	// UIFiles serves an embedded client when UIDir is unset.
	UIFiles fs.FS
	// ConfigFiles lists the config files read, relative to Root.
	ConfigFiles func() []string
	// Installed compares the generated files of one target with disk.
	// Optional; without it every view says installed is not checked.
	Installed func(target string, cfg *config.Config, b spec.Bundle) (InstalledState, error)
	// Now stamps each view; nil means the current time.
	Now func() time.Time
	// UserLevel serves the user-level configuration, as Options.UserLevel.
	UserLevel bool
	// ProjectRoot is the project a user-level server started in, so the
	// page can offer the way back. Empty for a project server.
	ProjectRoot string
	// Version is the agnostic-ai release that serves, as --version
	// prints it, so the page can name it. Empty leaves it out.
	Version string
	// Requires reads the config's requires as written, and whether the
	// running build is inside it, on each health request: nil met when
	// the build is not a release the check can place. An empty requires,
	// or a nil Requires, leaves both out.
	Requires func() (requires string, met *bool)
	// ScanningSince is when the running conversation scan began, zero
	// while none runs; nil leaves it out of health.
	ScanningSince  func() time.Time
	AllowedOrigins []string
}

// HealthPath reports which configuration the server reads. It reads
// the config's requires but loads no specs, so callers may answer it
// without waiting for other requests.
const HealthPath = "/api/health"

// Endpoint paths.
const (
	pathView   = "/api/views/authority"
	pathImpact = "/api/views/authority/impact"
	pathSchema = "/api/views/authority/schema"
	pathHealth = HealthPath
)

// maxProposalBytes bounds a proposal body.
const maxProposalBytes = 1 << 20

type handler struct {
	load Loader
	opts HandlerOptions
	// mu serializes requests: loading specs and comparing generated
	// files touch process-wide state.
	mu       sync.Mutex
	identity serverIdentity
}

type serverIdentity struct {
	OK        bool   `json:"ok"`
	Root      string `json:"root"`
	UserLevel bool   `json:"global"`
	UI        bool   `json:"ui"`
	// ProjectRoot is set only on a user-level server started in a project.
	ProjectRoot string `json:"projectRoot,omitempty"`
	// Version is the agnostic-ai release that serves this page.
	Version string `json:"version,omitempty"`
	// Requires and RequiresMet are set only when the config sets
	// requires; RequiresMet is null when the build cannot be placed.
	Requires    string          `json:"requires,omitempty"`
	RequiresMet json.RawMessage `json:"requiresMet,omitempty"`
	// ScanningSince is when the running conversation scan began; empty
	// while none runs.
	ScanningSince string `json:"scanningSince,omitempty"`
}

type Route struct {
	Method     string
	Path       string
	Handler    http.Handler
	Serialized bool
}

type endpoint struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	Description string `json:"description"`
	query       string
	handle      func(*handler, http.ResponseWriter, *http.Request)
	serialized  bool
}

func endpoints() []endpoint {
	return []endpoint{
		{Method: http.MethodGet, Path: pathView, query: "?agentId=<id>&target=<tool>", Description: "The Authority view for one subject on one coding tool.", handle: (*handler).view, serialized: true},
		{Method: http.MethodPost, Path: pathImpact, Description: "The impact of a proposed permission change, computed on a copy of the specs; nothing is written.", handle: (*handler).impact, serialized: true},
		{Method: http.MethodGet, Path: pathSchema, Description: "The schema version and these endpoints.", handle: (*handler).schema, serialized: true},
		{Method: http.MethodGet, Path: pathHealth, Description: "The project root and scope this server reads, whether it serves the web interface, the agnostic-ai version that serves it, the config's requires and whether that version meets it, when the running conversation scan began, and for a user-level server the project it started in.", handle: (*handler).health},
	}
}

func (e endpoint) bind(h *handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if allowMethod(w, r, e.Method) {
			e.handle(h, w, r)
		}
	}
}

// NewHandler serves the Authority view as JSON, and the built client
// when HandlerOptions.UIDir or UIFiles is set.
func NewHandler(load Loader, opts HandlerOptions) http.Handler {
	h := newHandler(load, opts)
	mux := h.fallbackMux()
	for _, e := range endpoints() {
		mux.Handle(e.Path, e.bind(h))
	}
	return CORS(mux, opts.AllowedOrigins...)
}

// ServerRoutes binds the API and its fallback to the same authority state.
func ServerRoutes(load Loader, opts HandlerOptions) ([]Route, http.Handler) {
	h := newHandler(load, opts)
	definitions := endpoints()
	routes := make([]Route, 0, len(definitions))
	for _, e := range definitions {
		routes = append(routes, Route{
			Method: e.Method, Path: e.Path, Handler: CORS(e.bind(h), opts.AllowedOrigins...), Serialized: e.serialized,
		})
	}
	return routes, CORS(h.fallbackMux(), opts.AllowedOrigins...)
}

func newHandler(load Loader, opts HandlerOptions) *handler {
	h := &handler{load: load, opts: opts, identity: serverIdentity{OK: true, Root: absoluteRoot(opts.Root), UserLevel: opts.UserLevel, UI: opts.UIDir != "" || opts.UIFiles != nil, Version: opts.Version}}
	if opts.UserLevel && opts.ProjectRoot != "" {
		h.identity.ProjectRoot = absoluteRoot(opts.ProjectRoot)
	}
	return h
}

func (h *handler) fallbackMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, fmt.Errorf("no endpoint at %s", r.URL.Path))
	})
	mux.HandleFunc("/", h.ui)
	return mux
}

func absoluteRoot(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return root
}

func (h *handler) view(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cfg, b, err := h.load()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	q := r.URL.Query()
	v, err := Build(cfg, b, h.options(cfg, b, q.Get("agentId"), q.Get("target")))
	if err != nil {
		writeError(w, statusOf(err), err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *handler) impact(w http.ResponseWriter, r *http.Request) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, errors.New("use Content-Type application/json"))
		return
	}
	var p Proposal
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProposalBytes))
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid proposal: %w", err))
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeError(w, http.StatusBadRequest, errors.New("proposal must contain one JSON object"))
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	cfg, b, err := h.load()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	res, err := Impact(cfg, b, h.options(cfg, b, p.AgentID, p.Target), p)
	if err != nil {
		writeError(w, statusOf(err), err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) schema(w http.ResponseWriter, r *http.Request) {
	documented := endpoints()
	for i := range documented {
		documented[i].Path += documented[i].query
	}
	writeJSON(w, http.StatusOK, struct {
		SchemaVersion string     `json:"schemaVersion"`
		Endpoints     []endpoint `json:"endpoints"`
	}{SchemaVersion: SchemaVersion, Endpoints: documented})
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	identity := h.identity
	if h.opts.Requires != nil {
		if requires, met := h.opts.Requires(); requires != "" {
			identity.Requires = requires
			identity.RequiresMet = json.RawMessage("null")
			if met != nil {
				identity.RequiresMet = json.RawMessage(strconv.FormatBool(*met))
			}
		}
	}
	if h.opts.ScanningSince != nil {
		if since := h.opts.ScanningSince(); !since.IsZero() {
			identity.ScanningSince = since.UTC().Format(time.RFC3339)
		}
	}
	writeJSON(w, http.StatusOK, identity)
}

func (h *handler) ui(w http.ResponseWriter, r *http.Request) {
	files := h.opts.UIFiles
	if h.opts.UIDir != "" {
		files = os.DirFS(h.opts.UIDir)
	}
	if files == nil {
		writeError(w, http.StatusNotFound, errors.New("no client is served here; the API lives under /api"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, errors.New("use GET or HEAD"))
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
		http.FileServer(http.FS(files)).ServeHTTP(w, r)
		return
	}
	if path.Ext(name) != "" || name == "assets" || strings.HasPrefix(name, "assets/") {
		http.NotFound(w, r)
		return
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("client index.html is missing"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
}

// options builds the view options for one request.
func (h *handler) options(cfg *config.Config, b spec.Bundle, agentID, target string) Options {
	opts := Options{
		Root:        h.opts.Root,
		AgentID:     agentID,
		Target:      target,
		FileMatches: !h.opts.UserLevel,
		ConfigFiles: h.configFiles(),
		UserLevel:   h.opts.UserLevel,
	}
	if h.opts.Now != nil {
		opts.Now = h.opts.Now()
	}
	if h.opts.Installed == nil {
		return opts
	}
	resolved, err := resolveTarget(cfg, target)
	if err != nil {
		return opts
	}
	if state, err := h.opts.Installed(resolved, cfg, b); err == nil {
		opts.Installed = map[string]InstalledState{resolved: state}
	}
	return opts
}

func (h *handler) configFiles() []string {
	if h.opts.ConfigFiles == nil {
		return nil
	}
	return h.opts.ConfigFiles()
}

// statusOf maps an error to its HTTP status: an unknown agent or target
// is not found, anything else a server failure.
func statusOf(err error) int {
	if _, ok := errors.AsType[*NotFoundError](err); ok {
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}

func allowMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("method %s is not allowed here; use %s", r.Method, method))
	return false
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{Error: preview.RedactText(err.Error())})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
