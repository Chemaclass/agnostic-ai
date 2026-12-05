package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// linkedRuleProject is a Git project that tracks a rule linked to .env, as a
// pull can bring. .env is not ignored yet, so the link loads.
func linkedRuleProject(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv(envUserRoot, t.TempDir())
	root := budgetProject(t, "targets: [claude]\n")
	gitInit(t, root)
	writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
	link := filepath.Join(root, ".agnostic-ai", "rules", "style.md")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", "other.md"), "---\nname: other\n---\nKeep functions small.\n")
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, ".env")), link)
	git(t, root, "add", "-f", ".agnostic-ai/rules/style.md")
	return root
}

func servedStatus(t *testing.T, srv *httptest.Server, route string) int {
	t.Helper()
	resp, err := http.Get(srv.URL + route)
	if err != nil {
		t.Error(err)
		return 0
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

// A server outlives the repository state it first read: a pull, a git add or
// an edit of .gitignore made after a request must show in the next one (#4590).
func TestServe_ReadRoutesSeeAnIgnoreChangeMadeBetweenRequests(t *testing.T) {
	routes := map[string]func(root string) string{
		"context":  func(string) string { return contextViewPath + "?target=claude" },
		"overview": func(string) string { return overview.OverviewPath },
		"source": func(root string) string {
			return sourceViewPath + "?path=" + url.QueryEscape(absSlash(t, filepath.Join(root, ".agnostic-ai", "rules", "other.md")))
		},
	}
	for name, route := range routes {
		t.Run(name, func(t *testing.T) {
			root := linkedRuleProject(t)
			srv := httptest.NewServer(newServeMux(nil, authority.HandlerOptions{Root: root}, serveMuxOptions{compareInstalled: true}))
			defer srv.Close()
			path := route(root)

			if status := servedStatus(t, srv, path); status != http.StatusOK {
				t.Fatalf("before the change: status %d, want 200", status)
			}
			if status := servedStatus(t, srv, path); status != http.StatusOK {
				t.Fatalf("asked again with no change: status %d, want 200", status)
			}
			writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")

			resp, err := http.Get(srv.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			data, _ := io.ReadAll(resp.Body)
			body := string(data)
			if resp.StatusCode == http.StatusOK || !strings.Contains(body, "Git ignores") {
				t.Fatalf("after .gitignore gained .env: status %d, body %q, want the refusal a new server gives", resp.StatusCode, body)
			}
			if strings.Contains(body, linkedMarker) {
				t.Errorf("the refusal leaks the linked text: %s", body)
			}
		})
	}
}

// Requests that overlap with changes to the repository neither race on the
// shared Git answers nor end with an answer older than the last change.
func TestServe_RequestsDuringGitChangesShareTheGitAnswersSafely(t *testing.T) {
	root := linkedRuleProject(t)
	srv := httptest.NewServer(newServeMux(nil, authority.HandlerOptions{Root: root}, serveMuxOptions{compareInstalled: true}))
	defer srv.Close()
	paths := []string{contextViewPath + "?target=claude", overview.OverviewPath}

	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			servedStatus(t, srv, paths[i%len(paths)])
		})
	}
	wg.Wait()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".env\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		wg.Go(func() {
			if status := servedStatus(t, srv, contextViewPath+"?target=claude"); status == http.StatusOK {
				t.Errorf("request %d after the change loaded the ignored link", i)
			}
		})
	}
	wg.Wait()
}
