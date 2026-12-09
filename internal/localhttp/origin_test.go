package localhttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestAllowed_RequiresLoopbackHostAndExactOrigin(t *testing.T) {
	cases := []struct {
		name, host, origin, site string
		allowed                  []string
		want                     bool
	}{
		{name: "CLI", host: "127.0.0.1:4310", want: true},
		{name: "same origin", host: "localhost:4310", origin: "http://localhost:4310", want: true},
		{name: "IPv6", host: "[::1]:4310", origin: "http://[::1]:4310", want: true},
		{name: "foreign host", host: "attacker.example", want: false},
		{name: "foreign IP", host: "192.0.2.1:4310", want: false},
		{name: "malformed host", host: "localhost:bad", want: false},
		{name: "other local port", host: "127.0.0.1:4310", origin: "http://127.0.0.1:5173", want: false},
		{name: "other local name", host: "127.0.0.1:4310", origin: "http://localhost:4310", want: false},
		{name: "explicit origin", host: "127.0.0.1:4310", origin: "http://localhost:5173", allowed: []string{"http://localhost:5173"}, want: true},
		{name: "origin path", host: "127.0.0.1:4310", origin: "http://127.0.0.1:4310/", want: false},
		{name: "null origin", host: "127.0.0.1:4310", origin: "null", want: false},
		{name: "cross-site without origin", host: "127.0.0.1:4310", site: "cross-site", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/health", nil)
			req.Host = tc.host
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", tc.site)
			if got := RequestAllowed(req, tc.allowed...); got != tc.want {
				t.Errorf("allowed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCORS_ExplainsRefusedBrowserNavigation(t *testing.T) {
	h := CORS(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("refusal called the application")
	}))
	for _, tc := range []struct {
		path, mode, contentType string
	}{
		{"/", "navigate", "text/html"},
		{"/api/health", "navigate", "application/json"},
		{"/", "", "application/json"},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+tc.path, nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.Header.Set("Sec-Fetch-Mode", tc.mode)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.HasPrefix(rec.Header().Get("Content-Type"), tc.contentType) {
			t.Errorf("%s %s: status %d, content type %s", tc.path, tc.mode, rec.Code, rec.Header().Get("Content-Type"))
		}
		if tc.contentType == "text/html" && !strings.Contains(rec.Body.String(), "paste it into a new tab") {
			t.Error("the page does not explain how to open the interface")
		}
		if tc.contentType == "application/json" && rec.Body.String() != "{\"error\":\"request host or origin is not allowed\"}\n" {
			t.Errorf("%s %s: JSON error = %q", tc.path, tc.mode, rec.Body.String())
		}
	}
}
