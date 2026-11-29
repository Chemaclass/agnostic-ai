package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/mcpprobe"
	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// fakeMCP answers initialize and tools/list over streamable HTTP when the
// request carries the expected bearer token.
func fakeMCP(t *testing.T, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		result := map[string]any{"protocolVersion": mcpprobe.ProtocolVersion}
		if req.Method == "tools/list" {
			result = map[string]any{"tools": []any{map[string]any{"name": "send_email", "description": "Send one email."}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMCPTools_ListsAndCachesToolsTheOverviewThenReadsOffline(t *testing.T) {
	home := isolateMCPToolsCache(t)
	source := filepath.Join(home, "source")
	t.Setenv("AGNOSTIC_AI_HOME", source)
	t.Setenv("FAKE_MCP_TOKEN", "s3cret")
	srv := fakeMCP(t, "s3cret")
	writeFile(t, filepath.Join(source, "agnostic-ai.yaml"), "targets: [claude]\n")
	writeFile(t, filepath.Join(source, "AGNOSTIC_AI.md"), "Shared\n")
	writeFile(t, filepath.Join(source, "mcps", "mail.yaml"), fmt.Sprintf("name: mail\ntype: http\nurl: %s\nheaders:\n  Authorization: Bearer ${FAKE_MCP_TOKEN}\n", srv.URL))
	writeFile(t, filepath.Join(source, "mcps", "unset.yaml"), fmt.Sprintf("name: unset\ntype: http\nurl: %s\nheaders:\n  Authorization: Bearer ${NOT_SET_ANYWHERE_TOKEN}\n", srv.URL))

	out, err := runCLI(t, "mcp", "tools", "--scope", "user")
	if err == nil || err.Error() != "1 of 2 servers could not be listed" {
		t.Fatalf("mcp tools error = %v, want the count of failed servers\n%s", err, out)
	}
	for _, want := range []string{"mail: 1 tool: send_email", "unset: not listed: NOT_SET_ANYWHERE_TOKEN is not set"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "s3cret") {
		t.Error("output shows the resolved credential")
	}

	srv.Close() // The overview must not connect.
	in, err := userOverviewInputs()
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*overview.ToolListing{}
	for _, s := range overview.Build(in).Sections {
		for _, it := range s.Items {
			if it.Tools != nil {
				tools[it.Name] = it.Tools
			}
		}
	}
	if l := tools["mail"]; l == nil || l.State != overview.ToolsListed || len(l.Tools) != 1 || l.Tools[0].Name != "send_email" || l.Command != "agnostic-ai mcp tools --scope user" {
		t.Errorf("mail = %+v", l)
	}
	if l := tools["unset"]; l == nil || l.State != overview.ToolsFailed {
		t.Errorf("unset = %+v", l)
	}
}

// mcpToolsProject is a project whose MCP specs are the given files.
func mcpToolsProject(t *testing.T, specs map[string]string) string {
	t.Helper()
	isolateMCPToolsCache(t)
	dir := newProject(t)
	t.Setenv("AGNOSTIC_AI_HOME", t.TempDir())
	for name, body := range specs {
		writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", name+".yaml"), body)
	}
	return dir
}

// A server that cannot be listed fails the run, so a script can tell,
// and the listing is still cached for view and serve (#4200).
func TestMCPTools_FailsWhenAServerCannotBeListedAndStillCaches(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := mcpToolsProject(t, map[string]string{
		"broken": fmt.Sprintf("command: %q\nargs: [\"-test.run=^$\"]\n", exe),
	})

	for _, args := range [][]string{{"mcp", "tools"}, {"mcp", "tools", "--json"}} {
		out, err := runCLI(t, args...)
		if err == nil || err.Error() != "1 of 1 server could not be listed" {
			t.Fatalf("%v error = %v, want the count of failed servers\n%s", args, err, out)
		}
		if !strings.Contains(out, "broken") {
			t.Errorf("%v output lacks the failed server:\n%s", args, out)
		}
	}
	cached := mcpprobe.LoadCache(dir).Servers["broken"]
	if cached.Error == "" || cached.Skipped {
		t.Errorf("cached listing = %+v, want the failure", cached)
	}
}

// A disabled server and an sse or ws server are left out on purpose:
// they do not fail the run. A type nothing speaks is a failure.
func TestMCPTools_SkippedServersDoNotFailTheRun(t *testing.T) {
	skipped := map[string]string{
		"off":    "command: unused\ndisabled: true\n",
		"events": "type: sse\nurl: http://127.0.0.1:1/sse\n",
		"socket": "type: ws\nurl: ws://127.0.0.1:1/ws\n",
	}
	dir := mcpToolsProject(t, skipped)
	out, err := runCLI(t, "mcp", "tools")
	if err != nil {
		t.Fatalf("mcp tools: %v\n%s", err, out)
	}
	for _, want := range []string{"off: not listed: disabled in its spec", "events: not listed: transport not supported: sse", "socket: not listed: transport not supported: ws"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for name, r := range mcpprobe.LoadCache(dir).Servers {
		if !r.Skipped || r.Error == "" {
			t.Errorf("cached %s = %+v, want a skipped server with its reason", name, r)
		}
	}

	writeFile(t, filepath.Join(dir, ".agnostic-ai", "mcps", "typo.yaml"), "type: htpp\nurl: http://127.0.0.1:1/mcp\n")
	out, err = runCLI(t, "mcp", "tools")
	if err == nil || err.Error() != "1 of 1 server could not be listed" {
		t.Fatalf("mcp tools error = %v, want the unknown type counted as a failure\n%s", err, out)
	}
}

// With no user-level folder there are no servers: that is not an error,
// as in a project with no servers (#4200).
func TestMCPTools_UserScopeWithoutAFolderReportsNoServers(t *testing.T) {
	home := isolateMCPToolsCache(t)
	silence(t)
	testutil.Chdir(t, t.TempDir())
	t.Setenv("AGNOSTIC_AI_HOME", "")
	for _, tc := range []struct{ flag, want string }{{"", "No MCP servers are configured.\n"}, {"--json", `"servers": {}`}} {
		args := []string{"mcp", "tools", "--scope", "user"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("%v output = %q, want %q", args, out, tc.want)
		}
	}
	if _, err := os.Lstat(filepath.Join(home, ".agnostic-ai")); !os.IsNotExist(err) {
		t.Errorf("the run created the user-level folder: %v", err)
	}
}

// A timeout that can never pass is refused before any server is tried,
// so it cannot replace a good listing with timeouts (#4200).
func TestMCPTools_RefusesATimeoutThatIsNotPositive(t *testing.T) {
	dir := mcpToolsProject(t, map[string]string{"off": "command: unused\ndisabled: true\n"})
	path, err := mcpprobe.CachePath(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"0", "-1s"} {
		out, err := runCLI(t, "mcp", "tools", "--timeout="+value)
		if err == nil || !strings.Contains(err.Error(), "--timeout must be greater than 0") {
			t.Errorf("--timeout=%s error = %v\n%s", value, err, out)
		}
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("a refused run wrote the cache: %v", err)
	}
}

// A server that never replies is reported as a timeout with the limit
// and the flag that raises it, not as the raw context error.
func TestMCPTools_NamesTheTimeoutOfAServerThatNeverReplies(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	mcpToolsProject(t, map[string]string{"slow": "type: http\nurl: " + srv.URL + "\n"})

	out, err := runCLI(t, "mcp", "tools", "--timeout", "50ms")
	if err == nil {
		t.Errorf("a timed out server passed:\n%s", out)
	}
	if want := "slow: not listed: timed out after 50ms; raise --timeout\n"; !strings.Contains(out, want) {
		t.Errorf("output = %q, want %q", out, want)
	}
}

// A disabled server and an sse or ws server are skipped, not failed,
// when the run is canceled or the timeout is too short to try anything.
func TestMCPTools_CanceledRunStillSkipsServersLeftOutOnPurpose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	want := map[string]string{"off": "disabled in its spec", "events": "transport not supported: sse", "socket": "transport not supported: ws"}
	entries := []spec.Entry{
		{Name: "off", Meta: map[string]any{"command": "unused", "disabled": true}},
		{Name: "events", Meta: map[string]any{"type": "sse", "url": "http://127.0.0.1:1/sse"}},
		{Name: "socket", Meta: map[string]any{"type": "ws", "url": "ws://127.0.0.1:1/ws"}},
	}
	cache := listMCPTools(ctx, t.TempDir(), entries, time.Second, "test")
	for name, reason := range want {
		if result := cache.Servers[name]; !result.Skipped || result.Error != reason {
			t.Errorf("%s = %+v, want it skipped with %q", name, result, reason)
		}
	}
	if err := mcpToolsFailure(cache); err != nil {
		t.Errorf("a canceled run with only skipped servers failed: %v", err)
	}

	mcpToolsProject(t, map[string]string{
		"off":    "command: unused\ndisabled: true\n",
		"events": "type: sse\nurl: http://127.0.0.1:1/sse\n",
		"socket": "type: ws\nurl: ws://127.0.0.1:1/ws\n",
	})
	out, err := runCLI(t, "mcp", "tools", "--timeout", "1ns")
	if err != nil {
		t.Errorf("a run with only skipped servers failed: %v\n%s", err, out)
	}
	for name, reason := range want {
		if line := name + ": not listed: " + reason + "\n"; !strings.Contains(out, line) {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
}

// Only the server's own deadline names --timeout. Another deadline keeps
// its text, and a failed cleanup is never dropped from it.
func TestMCPProbeFailure_NamesTheFlagOnlyForTheServerDeadline(t *testing.T) {
	dial := &url.Error{Op: "Post", URL: "http://127.0.0.1:1/mcp", Err: context.DeadlineExceeded}
	cleanup := errors.New("terminate MCP process group: hunter2 refused")
	withCleanup := mcpprobe.WithCleanupError(fmt.Errorf("initialize: %w", context.DeadlineExceeded), cleanup)
	// A cleanup step has its own limit: its deadline is not the probe's.
	slowCleanup := mcpprobe.WithCleanupError(errors.New("initialize: the server closed its output before replying"), fmt.Errorf("await MCP process job: %w", context.DeadlineExceeded))
	for name, tc := range map[string]struct {
		err      error
		timedOut bool
		want     string
	}{
		"server deadline":                {fmt.Errorf("initialize: %w", context.DeadlineExceeded), true, "timed out after 2m0s; raise --timeout"},
		"another deadline, live limit":   {fmt.Errorf("initialize: %w", dial), false, `initialize: Post "http://127.0.0.1:1/mcp": context deadline exceeded`},
		"server deadline, cleanup":       {withCleanup, true, "timed out after 2m0s; raise --timeout; terminate MCP process group: " + preview.Redacted + " refused"},
		"another deadline, cleanup":      {withCleanup, false, "initialize: context deadline exceeded; terminate MCP process group: " + preview.Redacted + " refused"},
		"limit passed, other failure":    {errors.New("HTTP 500"), true, "HTTP 500"},
		"limit passed, cleanup deadline": {slowCleanup, true, "initialize: the server closed its output before replying; await MCP process job: context deadline exceeded"},
		"start failed, cleanup deadline": {fmt.Errorf("start server: %w", slowCleanup), true, "start server: initialize: the server closed its output before replying; await MCP process job: context deadline exceeded"},
		"cleanup deadline alone":         {mcpprobe.WithCleanupError(nil, context.DeadlineExceeded), true, "context deadline exceeded"},
	} {
		if got := mcpProbeFailure(tc.err, tc.timedOut, 2*time.Minute, []string{"hunter2"}); got != tc.want {
			t.Errorf("%s: text = %q, want %q", name, got, tc.want)
		}
	}
}
