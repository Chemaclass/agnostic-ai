package companionapp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// redirectServer stands in for github.com/<owner>/<repo>/releases/latest:
// it answers with one 302 and never serves a body, exactly as GitHub does.
func redirectServer(t *testing.T, status int, location string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchLatestReleaseFrom_ReadsTheTagFromTheRedirect(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Location", "https://github.com/Chemaclass/agnostic-ai/releases/tag/v9.9.9")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	tag, err := fetchLatestReleaseFrom(srv.URL, time.Second)
	if err != nil {
		t.Fatalf("fetchLatestReleaseFrom: %v", err)
	}
	if tag != "9.9.9" {
		t.Errorf("tag = %q, want %q", tag, "9.9.9")
	}
	if gotUA == "" {
		t.Errorf("User-Agent header was empty")
	}
}

// The redirect must not be followed: the tag lives in the Location header,
// and the page it points at is a few hundred kilobytes of HTML.
func TestFetchLatestReleaseFrom_DoesNotFollowTheRedirect(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/releases/tag/v1.2.3" {
			_, _ = w.Write([]byte("<html>release page</html>"))
			return
		}
		w.Header().Set("Location", "/releases/tag/v1.2.3")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	tag, err := fetchLatestReleaseFrom(srv.URL+"/releases/latest", time.Second)
	if err != nil {
		t.Fatalf("fetchLatestReleaseFrom: %v", err)
	}
	if tag != "1.2.3" {
		t.Errorf("tag = %q, want %q", tag, "1.2.3")
	}
	if hits != 1 {
		t.Errorf("server hits = %d, want 1 (the redirect was followed)", hits)
	}
}

func TestFetchLatestReleaseFrom_NamesRateLimiting(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
		srv := redirectServer(t, status, "")
		_, err := fetchLatestReleaseFrom(srv.URL, time.Second)
		if !errors.Is(err, ErrReleaseRateLimited) {
			t.Fatalf("status %d: err = %v, want ErrReleaseRateLimited", status, err)
		}
		if !strings.Contains(err.Error(), "rate") {
			t.Errorf("status %d: %q does not say it was rate limited", status, err)
		}
		if strings.Contains(err.Error(), "403 Forbidden") {
			t.Errorf("status %d: %q still leaks a bare HTTP status", status, err)
		}
	}
}

func TestFetchLatestReleaseFrom_NamesAnAbsentRelease(t *testing.T) {
	srv := redirectServer(t, http.StatusNotFound, "")
	_, err := fetchLatestReleaseFrom(srv.URL, time.Second)
	if !errors.Is(err, ErrNoPublishedRelease) {
		t.Fatalf("err = %v, want ErrNoPublishedRelease", err)
	}
	if strings.Contains(err.Error(), "rate") {
		t.Errorf("%q blames rate limiting for a missing release", err)
	}
}

// A 302 that lands anywhere but a tag page means there is nothing tagged
// yet, which reads the same to the user as an absent release.
func TestFetchLatestReleaseFrom_RejectsARedirectWithoutATag(t *testing.T) {
	srv := redirectServer(t, http.StatusFound, "https://github.com/Chemaclass/agnostic-ai/releases")
	if _, err := fetchLatestReleaseFrom(srv.URL, time.Second); !errors.Is(err, ErrNoPublishedRelease) {
		t.Fatalf("err = %v, want ErrNoPublishedRelease", err)
	}
}

func TestFetchLatestReleaseFrom_ReportsAnUnexpectedStatus(t *testing.T) {
	srv := redirectServer(t, http.StatusInternalServerError, "")
	_, err := fetchLatestReleaseFrom(srv.URL, time.Second)
	if err == nil {
		t.Fatal("expected an error for 500")
	}
	if errors.Is(err, ErrReleaseRateLimited) || errors.Is(err, ErrNoPublishedRelease) {
		t.Errorf("%q misclassifies a server error", err)
	}
	if !strings.Contains(err.Error(), srv.URL) {
		t.Errorf("%q does not name the URL it failed on", err)
	}
}

// The API endpoint is the whole bug: 60 unauthenticated requests per hour
// per IP. Nothing may resolve the latest tag through it.
func TestLatestReleaseURLAvoidsTheRateLimitedAPI(t *testing.T) {
	if strings.Contains(LatestReleaseURL, "api.github.com") {
		t.Errorf("LatestReleaseURL = %q, want the github.com redirect", LatestReleaseURL)
	}
	if want := "https://github.com/Chemaclass/agnostic-ai/releases/latest"; LatestReleaseURL != want {
		t.Errorf("LatestReleaseURL = %q, want %q", LatestReleaseURL, want)
	}
}

func TestTagFromReleaseLocation(t *testing.T) {
	cases := map[string]string{
		"https://github.com/Chemaclass/agnostic-ai/releases/tag/v0.62.0": "0.62.0",
		"/releases/tag/v1.0.0-rc.1":                                      "1.0.0-rc.1",
		"https://github.com/Chemaclass/agnostic-ai/releases":             "",
		"": "",
	}
	for location, want := range cases {
		if got := tagFromReleaseLocation(location); got != want {
			t.Errorf("tagFromReleaseLocation(%q) = %q, want %q", location, got, want)
		}
	}
}

// A failed resolution used to vanish: printUpgradeInfo simply omitted the
// "Latest" line, so `upgrade --check` looked normal on a rate-limited
// network. Say why instead.
func TestStandalonePlatformError_WindowsInstallerGuidance(t *testing.T) {
	err := StandalonePlatformError("windows")
	if err == nil || !strings.Contains(err.Error(), "irm "+windowsInstallerURL+" | iex") {
		t.Errorf("Windows guidance = %v, want runnable installer command", err)
	}
}
