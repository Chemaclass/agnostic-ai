package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
)

// DiagnosticSeverity mirrors the LSP DiagnosticSeverity enum.
type DiagnosticSeverity int

const (
	SeverityError   DiagnosticSeverity = 1
	SeverityWarning DiagnosticSeverity = 2
)

// Position is a zero-based line/character offset.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a half-open [start, end) span within a document.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Diagnostic is one issue reported for a document.
type Diagnostic struct {
	Range    Range              `json:"range"`
	Severity DiagnosticSeverity `json:"severity,omitempty"`
	Code     string             `json:"code,omitempty"`
	Source   string             `json:"source,omitempty"`
	Message  string             `json:"message"`
}

// ServerCapabilities declares what the server supports.
type ServerCapabilities struct {
	TextDocumentSync TextDocumentSyncOptions `json:"textDocumentSync"`
}

type TextDocumentSyncOptions struct {
	OpenClose bool        `json:"openClose"`
	Change    int         `json:"change"`
	Save      SaveOptions `json:"save"`
}

type SaveOptions struct {
	IncludeText bool `json:"includeText"`
}

// ServerInfo identifies the server in the initialize response.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Linter is the callback the server calls to produce diagnostics for a
// project rooted at root. An error means the result is incomplete.
type Linter func(root string) (map[string][]Diagnostic, error)

// Server runs the LSP main loop reading from r and writing to w.
type Server struct {
	// Version is the version the server reports to the client in the
	// initialize response. Empty leaves it out.
	Version string

	r          *Reader
	w          *Writer
	linter     Linter
	root       string
	clientRoot bool
	published  map[string]bool
	clientURIs map[string]string
}

// New returns a Server that reads from r, writes to w, and delegates
// diagnostics to linter.
func New(r io.Reader, w io.Writer, linter Linter) *Server {
	return &Server{r: NewReader(r), w: NewWriter(w), linter: linter, published: map[string]bool{}, clientURIs: map[string]string{}}
}

// ClientNamedRoot reports whether the client named a root when it
// initialized. A root that is not a file URI counts. When it is false,
// the linter gets "." as the root.
func (s *Server) ClientNamedRoot() bool {
	return s.clientRoot
}

// Run reads messages until the stream closes or exit is received.
func (s *Server) Run() error {
	for {
		msg, err := s.r.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if perr, ok := errors.AsType[*parseError](err); ok {
				s.replyError(nil, errCodeParseError, perr.Error())
				continue
			}
			if ierr, ok := errors.AsType[*invalidRequestError](err); ok {
				s.replyError(ierr.id, errCodeInvalidRequest, ierr.Error())
				continue
			}
			return fmt.Errorf("lsp read: %w", err)
		}
		if msg.Method == "exit" {
			return nil
		}
		s.dispatch(msg)
	}
}

func (s *Server) dispatch(msg *Message) {
	switch msg.Method {
	case "initialize":
		s.handleInitialize(msg)
	case "initialized":
		// no-op notification
	case "textDocument/didOpen", "textDocument/didSave":
		s.publishFor(msg)
	case "textDocument/didClose":
		s.handleDidClose(msg)
	case "shutdown":
		s.reply(msg.ID, struct{}{})
	default:
		if msg.ID != nil {
			s.replyError(msg.ID, errCodeMethodNotFound,
				"method not supported: "+msg.Method)
		}
	}
}

func (s *Server) handleInitialize(msg *Message) {
	var params struct {
		RootURI          string `json:"rootUri"`
		RootPath         string `json:"rootPath"`
		WorkspaceFolders []struct {
			URI string `json:"uri"`
		} `json:"workspaceFolders"`
	}
	// A field of the wrong shape is skipped, and the others still decode.
	_ = json.Unmarshal(msg.Params, &params)
	switch {
	case params.RootURI != "":
		s.root = uriToPath(params.RootURI)
	case len(params.WorkspaceFolders) > 0 && params.WorkspaceFolders[0].URI != "":
		s.root = uriToPath(params.WorkspaceFolders[0].URI)
	case params.RootPath != "":
		s.root = params.RootPath
	}
	s.clientRoot = s.root != ""
	if s.root == "" {
		s.root = "."
	}
	s.reply(msg.ID, map[string]any{
		"capabilities": ServerCapabilities{
			TextDocumentSync: TextDocumentSyncOptions{OpenClose: true},
		},
		"serverInfo": ServerInfo{
			Name:    "agnostic-ai",
			Version: s.Version,
		},
	})
}

func (s *Server) publishFor(msg *Message) {
	var params struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		return
	}
	s.publishDiagnostics(params.TextDocument.URI)
}

func (s *Server) handleDidClose(msg *Message) {
	var params struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		return
	}
	delete(s.clientURIs, pathToURI(uriToPath(params.TextDocument.URI)))
	delete(s.published, params.TextDocument.URI)
	// Clear diagnostics for the closed file.
	s.notify("textDocument/publishDiagnostics", map[string]any{
		"uri":         params.TextDocument.URI,
		"diagnostics": []Diagnostic{},
	})
}

// publishDiagnostics runs the linter and sends results for all affected files.
func (s *Server) publishDiagnostics(triggerURI string) {
	if s.linter == nil {
		return
	}
	triggerIdentity := pathToURI(uriToPath(triggerURI))
	for uri := range s.published {
		if uri != triggerURI && pathToURI(uriToPath(uri)) == triggerIdentity {
			delete(s.published, uri)
			s.published[triggerURI] = true
		}
	}
	s.clientURIs[triggerIdentity] = triggerURI
	byPath, err := s.linter(s.root)
	byURI := map[string][]Diagnostic{}
	for path, diagnostics := range byPath {
		if err != nil && len(diagnostics) == 0 {
			continue
		}
		uri := pathToURI(path)
		if clientURI, ok := s.clientURIs[uri]; ok {
			uri = clientURI
		}
		byURI[uri] = diagnostics
	}
	if err == nil {
		for uri := range s.published {
			if _, ok := byURI[uri]; !ok {
				byURI[uri] = []Diagnostic{}
			}
		}
		if _, ok := byURI[triggerURI]; !ok {
			byURI[triggerURI] = []Diagnostic{}
		}
	} else if len(byURI) == 0 {
		s.notify("window/showMessage", map[string]any{
			"type":    1,
			"message": fmt.Sprintf("agnostic-ai could not analyze this workspace: %v. Fix the reported problem and save a project file to retry.", err),
		})
	}
	uris := slices.Sorted(maps.Keys(byURI))
	for _, uri := range uris {
		diagnostics := byURI[uri]
		if diagnostics == nil {
			diagnostics = []Diagnostic{}
		}
		s.notify("textDocument/publishDiagnostics", map[string]any{
			"uri":         uri,
			"diagnostics": diagnostics,
		})
		if len(diagnostics) == 0 {
			delete(s.published, uri)
		} else {
			s.published[uri] = true
		}
	}
}

func (s *Server) reply(id json.RawMessage, result any) {
	_ = s.w.Send(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func (s *Server) replyError(id json.RawMessage, code int, message string) {
	_ = s.w.Send(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   ResponseError{Code: code, Message: message},
	})
}

func (s *Server) notify(method string, params any) {
	_ = s.w.Send(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

// uriToPath converts a file:// URI to an OS path.
func uriToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return uri
	}
	p := u.Path
	if u.Host != "" && u.Host != "localhost" {
		p = "//" + u.Host + p
	}
	// On Windows, /C:/... → C:\...
	if len(p) > 2 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
		p = strings.ReplaceAll(p, "/", string(filepath.Separator))
	}
	return filepath.FromSlash(p)
}

// pathToURI converts an OS path to a file:// URI.
func pathToURI(path string) string {
	slashPath := filepath.ToSlash(path)
	if after, ok := strings.CutPrefix(slashPath, "//"); ok {
		host, rest, _ := strings.Cut(after, "/")
		return (&url.URL{Scheme: "file", Host: host, Path: "/" + rest}).String()
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	abs = filepath.ToSlash(abs)
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs
	}
	return (&url.URL{Scheme: "file", Path: abs}).String()
}
