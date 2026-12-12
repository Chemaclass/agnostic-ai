package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

type routeResponse struct {
	status int
	body   string
	allow  string
	cache  string
	media  string
	vary   int
}

func routeError(status int, message, allow string) routeResponse {
	return routeResponse{status, fmt.Sprintf("{\"error\":%q}\n", message), allow, "no-store", "application/json; charset=utf-8", 1}
}

func authorityRouteError(status int, message, allow string) routeResponse {
	response := routeError(status, message, allow)
	response.cache = ""
	response.vary = 2
	return response
}

func checkRouteResponse(t *testing.T, h http.Handler, req *http.Request, want routeResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	headers := rec.Result().Header
	vary := headers.Values("Vary")
	got := routeResponse{rec.Code, rec.Body.String(), headers.Get("Allow"), headers.Get("Cache-Control"), headers.Get("Content-Type"), len(vary)}
	if got != want || slices.ContainsFunc(vary, func(value string) bool { return value != "Origin" }) {
		t.Errorf("response = %+v, Vary %v\nwant %+v, Vary Origin", got, vary, want)
	}
}

func TestServeMux_RouteCompatibility(t *testing.T) {
	userAgentTestHome(t)
	opts := authority.HandlerOptions{Root: t.TempDir(), AllowedOrigins: []string{"http://localhost:5173"}}
	load := func() (*config.Config, spec.Bundle, error) {
		return nil, spec.Bundle{}, errors.New("fixture loader reached")
	}
	project := newServeMux(load, opts, serveMuxOptions{})
	opts.UserLevel = true
	opts.UIFiles = fstest.MapFS{"index.html": {Data: []byte("<html>fixture client</html>")}}
	user := newServeMux(load, opts, serveMuxOptions{
		session:   &webSession{},
		companion: testCompanionSecret,
		switches:  &switchHandler{peer: &switchPeer{root: t.TempDir(), userLevel: true}},
	})

	methodNotAllowed := routeError(405, "use POST", "")
	sendJSON := routeError(415, "send Content-Type: application/json", "")
	readOnly := routeError(405, "PATCH is not supported here; use GET", "GET, HEAD")
	postPaths := []string{
		"/api/edit/builtin", "/api/edit/targets", "/api/edit/value", "/api/edit/field",
		"/api/edit/permissions", "/api/edit/protected", "/api/edit/mcp", "/api/edit/hook", "/api/edit/spec/move",
		"/api/conversations/open", "/api/conversations/mark", "/api/conversations/rename", "/api/conversations/delete",
		"/api/conversations/prompt", "/api/conversations/send", "/api/conversations/stop-shell", "/api/conversations/stop-session",
		"/api/mailbox/send", "/api/mailbox/thread", "/api/mailbox/stage", "/api/mailbox/refs",
		"/api/mailbox/claim", "/api/mailbox/release", "/api/mailbox/conflict/dismiss", "/api/mailbox/handoff",
		"/api/mailbox/approve", "/api/mailbox/queue", "/api/mailbox/settings",
		"/api/approvals/ask", "/api/approvals/decide", "/api/settings", "/api/settings/sync",
		"/api/session/unlock", "/api/session/offer", "/api/global/create",
		"/api/changes/builtin", "/api/changes/builtin/preview", "/api/changes/builtin/apply",
		"/api/changes/builtin/undo", "/api/changes/builtin/cancel",
	}
	const base = "http://127.0.0.1:4310"
	for _, path := range postPaths {
		t.Run(path, func(t *testing.T) {
			checkRouteResponse(t, user, httptest.NewRequest(http.MethodPatch, base+path, nil), methodNotAllowed)
			checkRouteResponse(t, user, httptest.NewRequest(http.MethodPost, base+path, nil), sendJSON)
		})
	}
	for _, path := range []string{
		"/api/views/context", "/api/views/source", "/api/views/conversations", "/api/views/approvals",
		"/api/views/settings", "/api/mailbox/threads", "/api/mailbox/claims",
	} {
		t.Run(path, func(t *testing.T) {
			checkRouteResponse(t, user, httptest.NewRequest(http.MethodPatch, base+path, nil), readOnly)
		})
	}
	for _, path := range []string{"/api/health", "/api/views/authority", "/api/views/authority/schema"} {
		t.Run(path, func(t *testing.T) {
			checkRouteResponse(t, user, httptest.NewRequest(http.MethodHead, base+path, nil),
				authorityRouteError(405, "method HEAD is not allowed here; use GET", "GET"))
			checkRouteResponse(t, user, httptest.NewRequest(http.MethodPatch, base+path, nil),
				authorityRouteError(405, "method PATCH is not allowed here; use GET", "GET"))
		})
	}

	projectSettings := routeError(404, "User settings are served by the user-level server only: run agnostic-ai view --scope user.", "")
	plain404 := routeResponse{404, "404 page not found\n", "", "", "text/plain; charset=utf-8", 1}
	jsonMedia := "application/json; charset=utf-8"
	overview := routeResponse{405, "{\n  \"error\": \"PATCH is not supported here; use GET\"\n}\n", "GET, HEAD, OPTIONS", "no-store", jsonMedia, 2}
	builtinStatus := routeResponse{200, "{\"schemaVersion\":\"builtin-change/v1\",\"status\":\"idle\",\"name\":\"caveman\",\"enabled\":false,\"targets\":[],\"changes\":[],\"findings\":[],\"undoAvailable\":false,\"supported\":true}\n", "", "no-store", jsonMedia, 1}
	badBefore := routeError(400, "before must be a time such as 2026-11-01T12:00:00Z, the next value of the previous page", "")
	for _, tc := range []struct {
		name, method, path string
		h                  http.Handler
		body, origin       string
		want               routeResponse
	}{
		{"overview Allow", "PATCH", "/api/views/overview", user, "", "", overview},
		{"switch Allow", "PATCH", "/api/switch", user, "", "", routeError(405, "use POST", "POST")},
		{"switch media", "POST", "/api/switch", user, "", "", routeError(415, "use Content-Type application/json", "")},
		{"switch absent", "PATCH", "/api/switch", project, "", "", authorityRouteError(404, "no endpoint at /api/switch", "")},
		{"user create absent", "PATCH", "/api/global/create", project, "", "", authorityRouteError(404, "no endpoint at /api/global/create", "")},
		{"authority impact method", "PATCH", "/api/views/authority/impact", user, "", "", authorityRouteError(405, "method PATCH is not allowed here; use POST", "POST")},
		{"authority impact media", "POST", "/api/views/authority/impact", user, "", "", authorityRouteError(415, "use Content-Type application/json", "")},
		{"authority GET", "GET", "/api/views/authority", user, "", "", authorityRouteError(500, "fixture loader reached", "")},
		{"ordinary GET", "GET", "/api/views/conversations?before=bad", user, "", "", badBefore},
		{"ordinary HEAD", "HEAD", "/api/views/conversations?before=bad", user, "", "", badBefore},
		{"mailbox settings GET", "GET", "/api/mailbox/settings", user, "", "", routeResponse{200, "{\"approveAgentSends\":true}\n", "", "no-store", jsonMedia, 1}},
		{"mailbox settings HEAD", "HEAD", "/api/mailbox/settings", user, "", "", methodNotAllowed},
		{"mailbox absent before method", "PATCH", "/api/mailbox/claims", project, "", "", routeError(404, "Open the companion to use the mailbox.", "")},
		{"mailbox origin before method", "PATCH", "/api/mailbox/claims", user, "", "http://localhost:5173", routeError(403, "The mailbox is available from the local server origin only.", "")},
		{"settings view absent", "PATCH", "/api/views/settings", project, "", "", projectSettings},
		{"settings write absent", "PATCH", "/api/settings", project, "", "", projectSettings},
		{"settings sync absent", "PATCH", "/api/settings/sync", project, "", "", projectSettings},
		{"unlock absent before method", "PATCH", "/api/session/unlock", project, "", "", plain404},
		{"offer absent before method", "PATCH", "/api/session/offer", project, "", "", plain404},
		{"decide absent before method", "PATCH", "/api/approvals/decide", project, "", "", routeError(404, "no endpoint at /api/approvals/decide: only a server the companion started answers requests", "")},
		{"decide origin before supplied secret", "POST", "/api/approvals/decide", user, "{}", "http://localhost:5173", routeError(403, "edits are accepted from the server origin only", "")},
		{"decide missing supplied secret", "POST", "/api/approvals/decide", user, "{}", "", routeError(403, "Requests are answered from the companion only.", "")},
		{"builtin status GET", "GET", "/api/changes/builtin", project, "", "", builtinStatus},
		{"builtin status HEAD", "HEAD", "/api/changes/builtin", project, "", "", methodNotAllowed},
		{"builtin subtree wrong method", "GET", "/api/changes/builtin/unknown", project, "", "", methodNotAllowed},
		{"builtin base POST", "POST", "/api/changes/builtin", project, `{"id":"fixture"}`, "", routeError(404, "unknown change action", "")},
		{"builtin trailing slash", "POST", "/api/changes/builtin/", project, `{"id":"fixture"}`, "", routeError(404, "unknown change action", "")},
		{"builtin subtree body before action", "POST", "/api/changes/builtin/unknown", project, "{}", "", routeError(400, "apply, undo, and cancel require only a proposal id", "")},
		{"builtin subtree user scope before body", "POST", "/api/changes/builtin/unknown", user, "{", "", routeError(400, "Built-in preview, apply, undo, and cancel are available for projects only", "")},
		{"unknown endpoint", "POST", "/api/%3Cmissing%3E", user, "", "", authorityRouteError(404, "no endpoint at /api/<missing>", "")},
		{"known path with trailing slash", "PATCH", "/api/views/conversations/", user, "", "", authorityRouteError(404, "no endpoint at /api/views/conversations/", "")},
		{"preflight before routing", "OPTIONS", "/api/unknown", user, "", "", routeResponse{status: 204, vary: 1}},
		{"cors before method", "PATCH", "/api/session/unlock", project, "", "https://example.com", routeResponse{403, "{\"error\":\"request host or origin is not allowed\"}\n", "", "", jsonMedia, 1}},
		{"body cap before method", "PATCH", "/api/views/conversations", project, strings.Repeat("x", 1<<20+1), "", routeError(413, "The request is over the 1 MB limit.", "")},
		{"API only client fallback", "PATCH", "/app", project, "", "", authorityRouteError(404, "no client is served here; the API lives under /api", "")},
		{"client method", "PATCH", "/app", user, "", "", authorityRouteError(405, "use GET or HEAD", "GET, HEAD")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, base+tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			checkRouteResponse(t, tc.h, req, tc.want)
		})
	}
}
