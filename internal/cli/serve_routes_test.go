package cli

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/authority"
)

func TestServeMux_RouteCompatibilityWithLegacyMux(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestServeMux_RouteCompatibility$", "-test.timeout=30s")
	cmd.Env = append(os.Environ(), "GODEBUG=httpmuxgo121=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("legacy mux compatibility: %v\n%s", err, output)
	}
}

func TestServeMux_CompanionInboxPathsExist(t *testing.T) {
	routes, _ := newServeRoutes(nil, authority.HandlerOptions{}, serveMuxOptions{})
	paths := make(map[string]bool, len(routes))
	for _, route := range routes {
		if route.handler != nil {
			paths[route.path] = true
		}
	}
	path := filepath.Join("..", "..", "companion", "inbox.go")
	source, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var checked int
	for _, decl := range source.Decls {
		constants, ok := decl.(*ast.GenDecl)
		if !ok || constants.Tok != token.CONST {
			continue
		}
		for _, raw := range constants.Specs {
			constant := raw.(*ast.ValueSpec)
			for i, name := range constant.Names {
				if !strings.HasPrefix(name.Name, "server") || !strings.HasSuffix(name.Name, "Path") {
					continue
				}
				if i >= len(constant.Values) {
					t.Errorf("%s must specify the server path", name.Name)
					continue
				}
				literal, ok := constant.Values[i].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					t.Errorf("%s must specify a literal server path", name.Name)
					continue
				}
				value, err := strconv.Unquote(literal.Value)
				if err != nil || !paths[value] {
					t.Errorf("Companion inbox %s = %s has no server route", name.Name, literal.Value)
				}
				checked++
			}
		}
	}
	if checked == 0 {
		t.Error("no Companion inbox paths were checked")
	}
}

func serializeAPITestRoutes(next http.Handler) http.Handler {
	routes, _ := newServeRoutes(nil, authority.HandlerOptions{}, serveMuxOptions{})
	return serializeAPI(next, routes)
}

func serveTestRoutes(w http.ResponseWriter, r *http.Request, routes []serveRoute) {
	mux := http.NewServeMux()
	registerServeRoutes(mux, routes)
	mux.ServeHTTP(w, r)
}

// Direct handler tests bind their fixture's state to the production routes.
func (h *editHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveTestRoutes(w, r, editRoutes(h))
}

func (h *builtinChangeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveTestRoutes(w, r, builtinChangeRoutes(h))
}

func (h *conversationsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveTestRoutes(w, r, conversationRoutes(h))
}

func (h approvalsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveTestRoutes(w, r, approvalRoutes(h))
}

func (h *settingsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveTestRoutes(w, r, settingsRoutes(h))
}

func (h sessionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	serveTestRoutes(w, r, sessionRoutes(h))
}

func TestServeRoutes_ListsTheClaudeConfigFoldersItIsGiven(t *testing.T) {
	home := t.TempDir()
	for key, value := range map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, "config"), "APPDATA": filepath.Join(home, "config"), "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": filepath.Join(home, "codex")} {
		t.Setenv(key, value)
	}
	work, personal := filepath.Join(home, ".claude"), filepath.Join(home, ".claude-personal")
	ids := map[string]string{work: "11111111-1111-4111-8111-111111111111", personal: "22222222-2222-4222-8222-222222222222"}
	for dir, id := range ids {
		line, err := json.Marshal(map[string]any{
			"type": "user", "cwd": filepath.Join(home, "app"), "entrypoint": "cli", "timestamp": time.Now().UTC().Format(time.RFC3339),
			"message": map[string]any{"role": "user", "content": "Prompt of " + id},
		})
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "projects", "-app", id+".jsonl"), string(line)+"\n")
	}
	routes, _ := newServeRoutes(nil, authority.HandlerOptions{UserLevel: true}, serveMuxOptions{claudeDirs: []string{work, personal}})
	var list http.Handler
	for _, route := range routes {
		if route.method == http.MethodGet && route.path == conversationsViewPath {
			list = route.handler
		}
	}
	if list == nil {
		t.Fatal("no conversations list route")
	}

	rec := httptest.NewRecorder()
	list.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, conversationsViewPath, nil))

	var view struct {
		Conversations []struct {
			ID        string `json:"id"`
			ConfigDir string `json:"configDir"`
		} `json:"conversations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	tags := map[string]string{}
	for _, row := range view.Conversations {
		tags[row.ID] = row.ConfigDir
	}
	sep := string(filepath.Separator)
	if tags[ids[work]] != "~"+sep+".claude" || tags[ids[personal]] != "~"+sep+".claude-personal" {
		t.Errorf("rows = %v, want one from each listed folder, tagged", tags)
	}
}
