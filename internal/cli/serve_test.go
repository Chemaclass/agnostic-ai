package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestServe_RejectsAPIOnlyWithClientFlags(t *testing.T) {
	for _, flags := range [][]string{{"--api-only", "--open"}, {"--api-only", "--ui", "client"}} {
		cmd := newServeCmd()
		cmd.SetArgs(flags)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--api-only cannot be combined") {
			t.Errorf("%v: error = %v", flags, err)
		}
	}
}

func TestServe_ListsCloudSessionsOnlyOnAUserServer(t *testing.T) {
	cmd := newServeCmd()
	cmd.SetArgs([]string{"--cloud-sessions", "--api-only"})
	want := "[AAI-302] --cloud-sessions needs --scope user: cloud sessions belong to no project folder"
	if err := cmd.Execute(); err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestServe_RequireCompanionSecretRefusesToStartWithoutOne(t *testing.T) {
	for _, secret := range []string{"", "short"} {
		t.Setenv(companionSecretEnv, secret)
		cmd := newServeCmd()
		cmd.SetArgs([]string{"--api-only", "--addr", "127.0.0.1:0", "--dir", t.TempDir(), "--require-companion-secret"})
		want := "--require-companion-secret needs a secret of at least 32 characters in AGNOSTIC_AI_COMPANION_SECRET"
		if err := cmd.Execute(); err == nil || err.Error() != want {
			t.Errorf("secret %q: error = %v, want %q", secret, err, want)
		}
	}
}

func TestServe_TellsAnOlderCompanionToReinstall(t *testing.T) {
	t.Setenv(companionSecretEnv, "")
	t.Setenv(envUserRoot, t.TempDir())
	cmd := newServeCmd()
	cmd.SetArgs([]string{"--scope", "user", "--api-only", "--no-installed", "--addr", "127.0.0.1:0", "--stop-with-stdin", "--cloud-sessions"})
	cmd.SetIn(strings.NewReader(""))
	var out bytes.Buffer
	cmd.SetOut(&out)
	want := "This companion is older than agnostic-ai. Run: agnostic-ai companion install"
	if err := cmd.Execute(); err == nil || err.Error() != want || strings.Contains(out.String(), "Serving") {
		t.Errorf("error = %v, output %q; want %q before listening", err, out.String(), want)
	}
}

func TestServe_RequireCompanionSecretStartsWithOne(t *testing.T) {
	t.Setenv(companionSecretEnv, string(testCompanionSecret))
	cmd := newServeCmd()
	var out bytes.Buffer
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\n")
	cmd.SetArgs([]string{"--api-only", "--addr", "127.0.0.1:0", "--dir", project, "--stop-with-stdin", "--require-companion-secret"})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at http://127.0.0.1:") {
		t.Errorf("serve startup = %q, %v", out.String(), err)
	}
}

func TestServeMux_ServesHealthAndTheView(t *testing.T) {
	silence(t)
	testutil.Chdir(t, demoProject(t))
	src, err := openAuthoritySource(".", false)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(newServeMux(src.load, authority.HandlerOptions{Root: src.root, ConfigFiles: src.configFiles, AllowedOrigins: []string{"http://localhost:5173"}}, serveMuxOptions{compareInstalled: true}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var health struct {
		OK   bool   `json:"ok"`
		Root string `json:"root"`
	}
	err = json.NewDecoder(resp.Body).Decode(&health)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || !health.OK || health.Root == "" {
		t.Fatalf("health = %d %+v (%v)", resp.StatusCode, health, err)
	}

	resp, err = http.Get(srv.URL + "/api/views/authority?agentId=reviewer&target=claude")
	if err != nil {
		t.Fatal(err)
	}
	var v authority.View
	err = json.NewDecoder(resp.Body).Decode(&v)
	_ = resp.Body.Close()
	if err != nil || v.Agent.ID != "reviewer" || len(v.Snapshot.Revision) != 12 {
		t.Errorf("view = %s at %s, want reviewer (%v)", v.Agent.ID, v.Snapshot.Revision, err)
	}

	req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/api/views/overview", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	pre, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = pre.Body.Close()
	if pre.Header.Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Error("the mux does not answer a local preflight for routes mounted beside the authority view")
	}
}

func TestServeUntilInterrupted_StopsWithAnOpenConnectionThatSentNoRequest(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveUntilInterrupted(ctx, ln, http.NotFoundHandler()) }()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if resp, err := http.Get("http://" + ln.Addr().String()); err == nil {
		_ = resp.Body.Close()
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("stop = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve still waits for a connection that sent no request")
	}
}
