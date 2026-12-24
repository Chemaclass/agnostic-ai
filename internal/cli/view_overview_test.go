package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/authority"
	"github.com/chemaclass/agnostic-ai/internal/companionapp"
	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
	webui "github.com/chemaclass/agnostic-ai/ui"
)

func runViewCmd(t *testing.T, args ...string) string {
	t.Helper()
	cmd := newViewCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("view %v: %v", args, err)
	}
	return out.String()
}

func TestNewViewCmd_PrintsJSONThatParsesAsAnOverviewView(t *testing.T) {
	dir := t.TempDir()
	writeBareReadProject(t, dir)
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	out := runViewCmd(t, "--dir", dir, "--json")

	var view overview.View
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("output is not an overview view: %v\n%s", err, out)
	}
	if view.SchemaVersion != overview.SchemaVersion || len(view.Sections) != 5 || view.Snapshot.Project.Name != filepath.Base(dir) {
		t.Errorf("view = %+v", view)
	}
	if got := itemWithFinding(view, "LINT038"); got != "permissions" {
		t.Errorf("LINT038 sits on %q, want the permissions settings item", got)
	}
	if after, _ := os.Getwd(); after != before {
		t.Errorf("working directory moved from %s to %s", before, after)
	}
}

func TestNewViewCmd_LinksTheProjectGitHubRepositoryWithoutCredentials(t *testing.T) {
	dir := t.TempDir()
	writeBareReadProject(t, dir)
	isolateGit(t)
	git(t, dir, "init", "-q")
	git(t, dir, "remote", "add", "origin", "https://user:secret-token@github.com/octo/hello.git")

	out := runViewCmd(t, "--dir", dir, "--json")

	var view overview.View
	if err := json.Unmarshal([]byte(out), &view); err != nil {
		t.Fatalf("output is not an overview view: %v\n%s", err, out)
	}
	if view.Repository == nil || view.Repository.URL != "https://github.com/octo/hello" || view.Repository.Name != "octo/hello" {
		t.Errorf("repository = %+v, want octo/hello", view.Repository)
	}
	if strings.Contains(out, "secret-token") {
		t.Error("the overview exposes the remote's credentials")
	}
}

func TestView_HasNoSubcommands(t *testing.T) {
	for _, sub := range []string{"authority", "overview"} {
		_, err := runCLI(t, "view", sub)
		if err == nil || !strings.Contains(err.Error(), `unknown command "`+sub+`"`) {
			t.Errorf("view %s error = %v, want an unknown command", sub, err)
		}
	}
}

func TestView_DefaultSourceDoesNotMixProjectAndUserTargets(t *testing.T) {
	home := userOverviewHome(t)
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, opencode]\n")
	nested := filepath.Join(project, "src", "nested")
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	source := filepath.Join(home, "source")
	local := filepath.Join(source, "local")
	writeFile(t, filepath.Join(local, "agnostic-ai.yaml"), "targets: [codex]\n")
	writeFile(t, filepath.Join(local, "rules", "local-rule.md"), "---\nname: local-rule\n---\nLocal instructions.\n")
	localProject := filepath.Join(local, "projects", "service")
	writeFile(t, filepath.Join(localProject, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, opencode]\n")
	localAlias := filepath.Join(t.TempDir(), "local-alias")
	localAliasErr := os.Symlink(local, localAlias)
	userNested := filepath.Join(source, "rules")
	if err := os.MkdirAll(userNested, 0755); err != nil {
		t.Fatal(err)
	}
	nestedProject := filepath.Join(source, "projects", "service")
	writeFile(t, filepath.Join(nestedProject, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, opencode]\n")
	alias := filepath.Join(t.TempDir(), "alias")
	aliasErr := os.Symlink(nested, alias)

	for _, tc := range []struct {
		name, cwd     string
		args, targets []string
		userLevel     bool
	}{

		{name: "user-level local root", cwd: local, targets: []string{"codex"}, userLevel: true},
		{name: "user-level local child", cwd: filepath.Join(local, "rules"), targets: []string{"codex"}, userLevel: true},
		{name: "user-level local physical alias", cwd: localAlias, targets: []string{"codex"}, userLevel: true},
		{name: "project inside user-level local layer", cwd: localProject, targets: []string{"cursor", "opencode"}},
		{name: "explicit local directory as project", cwd: outside, args: []string{"--dir", local}, targets: []string{"codex"}},
		{name: "user source root", cwd: source, targets: []string{"codex"}, userLevel: true},
		{name: "user source child", cwd: userNested, targets: []string{"codex"}, userLevel: true},
		{name: "project inside user source", cwd: nestedProject, targets: []string{"cursor", "opencode"}},
		{name: "explicit user directory as project", cwd: outside, args: []string{"--dir", source}, targets: []string{"claude", "codex"}},
		{name: "PWD symlink to nested directory", cwd: alias, targets: []string{"cursor", "opencode"}},
		{name: "outside", cwd: outside, targets: []string{"codex"}, userLevel: true},
		{name: "project", cwd: project, targets: []string{"cursor", "opencode"}},
		{name: "nested", cwd: nested, targets: []string{"cursor", "opencode"}},
		{name: "explicit global", cwd: project, args: []string{"--scope", "user"}, targets: []string{"codex"}, userLevel: true},
		{name: "explicit directory", cwd: outside, args: []string{"--dir", project}, targets: []string{"cursor", "opencode"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.cwd == localAlias && localAliasErr != nil {
				t.Skipf("directory symlink unavailable: %v", localAliasErr)
			}
			if tc.cwd == alias && aliasErr != nil {
				t.Skipf("directory symlink unavailable: %v", aliasErr)
			}
			testutil.Chdir(t, tc.cwd)
			t.Setenv("PWD", tc.cwd)
			var view overview.View
			if err := json.Unmarshal([]byte(runViewCmd(t, append(tc.args, "--json")...)), &view); err != nil {
				t.Fatal(err)
			}
			if err := checkViewDiscoveryScope(view, tc.targets, tc.userLevel); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestView_RejectsInvalidSourcesBeforeOpeningBrowser(t *testing.T) {
	userOverviewHome(t)
	outside := t.TempDir()
	invalid := t.TempDir()
	writeFile(t, filepath.Join(invalid, "agnostic-ai.yaml"), "targets: [\n")
	nested := filepath.Join(invalid, "nested")
	if err := os.Mkdir(nested, 0755); err != nil {
		t.Fatal(err)
	}
	sourceOnly := t.TempDir()
	writeFile(t, filepath.Join(sourceOnly, ".agnostic-ai", "rules", "example.md"), "---\nname: example\n---\nExample.\n")
	file := filepath.Join(outside, "file")
	writeFile(t, file, "not a directory")
	for _, tc := range []struct {
		name, cwd, want string
		args            []string
	}{
		{name: "invalid project", cwd: invalid, want: "parse agnostic-ai.yaml"},
		{name: "nested invalid project", cwd: nested, want: "parse agnostic-ai.yaml"},
		{name: "missing directory", cwd: outside, args: []string{"--dir", filepath.Join(outside, "missing")}, want: "no such directory"},
		{name: "file directory", cwd: outside, args: []string{"--dir", file}, want: "not a directory"},
		{name: "explicit unconfigured directory", cwd: outside, args: []string{"--dir", outside}, want: "no agnostic-ai.yaml"},
		{name: "source-only directory needs config", cwd: outside, args: []string{"--dir", sourceOnly}, want: "no agnostic-ai.yaml"},
		{name: "conflicting flags", cwd: outside, args: []string{"--scope", "user", "--dir", outside}, want: "cannot be combined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Chdir(t, tc.cwd)
			for _, asJSON := range []bool{false, true} {
				opened := false
				cmd := newViewCmdWithBrowser(func(string) error { opened = true; return nil })
				cmd.SetOut(io.Discard)
				cmd.SetErr(io.Discard)
				args := append([]string{}, tc.args...)
				if asJSON {
					args = append(args, "--json")
				}
				cmd.SetArgs(args)
				if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%v error = %v, want %q", args, err, tc.want)
				}
				if opened {
					t.Error("opened browser for invalid source")
				}
			}
		})
	}
}

func TestView_OpensBrowserWithBundledUIAndSelectedOverview(t *testing.T) {
	home := userOverviewHome(t)
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, opencode]\n")
	nested := filepath.Join(project, "src")
	if err := os.Mkdir(nested, 0755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	source := filepath.Join(home, "source")
	local := filepath.Join(source, "local")
	writeFile(t, filepath.Join(local, "agnostic-ai.yaml"), "targets: [codex]\n")
	writeFile(t, filepath.Join(local, "rules", "local-rule.md"), "---\nname: local-rule\n---\nLocal instructions.\n")
	localProject := filepath.Join(local, "projects", "service")
	writeFile(t, filepath.Join(localProject, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, opencode]\n")
	localAlias := filepath.Join(t.TempDir(), "local-alias")
	localAliasErr := os.Symlink(local, localAlias)
	userNested := filepath.Join(source, "rules")
	if err := os.MkdirAll(userNested, 0755); err != nil {
		t.Fatal(err)
	}
	nestedProject := filepath.Join(source, "projects", "service")
	writeFile(t, filepath.Join(nestedProject, "agnostic-ai.yaml"), "version: 1\ntargets: [cursor, opencode]\n")
	alias := filepath.Join(t.TempDir(), "alias")
	aliasErr := os.Symlink(nested, alias)

	for _, tc := range []struct {
		name, cwd     string
		args, targets []string
		userLevel     bool
	}{

		{name: "user-level local root", cwd: local, targets: []string{"codex"}, userLevel: true},
		{name: "user-level local child", cwd: filepath.Join(local, "rules"), targets: []string{"codex"}, userLevel: true},
		{name: "user-level local physical alias", cwd: localAlias, targets: []string{"codex"}, userLevel: true},
		{name: "project inside user-level local layer", cwd: localProject, targets: []string{"cursor", "opencode"}},
		{name: "explicit local directory as project", cwd: outside, args: []string{"--dir", local}, targets: []string{"codex"}},
		{name: "user source root", cwd: source, targets: []string{"codex"}, userLevel: true},
		{name: "user source child", cwd: userNested, targets: []string{"codex"}, userLevel: true},
		{name: "project inside user source", cwd: nestedProject, targets: []string{"cursor", "opencode"}},
		{name: "explicit user directory as project", cwd: outside, args: []string{"--dir", source}, targets: []string{"claude", "codex"}},
		{name: "PWD symlink to nested directory", cwd: alias, targets: []string{"cursor", "opencode"}},
		{name: "outside", cwd: outside, targets: []string{"codex"}, userLevel: true},
		{name: "project", cwd: project, targets: []string{"cursor", "opencode"}},
		{name: "nested", cwd: nested, targets: []string{"cursor", "opencode"}},
		{name: "explicit global", cwd: project, args: []string{"--scope", "user"}, targets: []string{"codex"}, userLevel: true},
		{name: "explicit directory", cwd: outside, args: []string{"--dir", project}, targets: []string{"cursor", "opencode"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.cwd == localAlias && localAliasErr != nil {
				t.Skipf("directory symlink unavailable: %v", localAliasErr)
			}
			if tc.cwd == alias && aliasErr != nil {
				t.Skipf("directory symlink unavailable: %v", aliasErr)
			}
			testutil.Chdir(t, tc.cwd)
			t.Setenv("PWD", tc.cwd)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result := make(chan error, 1)
			opened := 0
			cmd := newViewCmdWithBrowser(func(url string) error {
				url = openedPage(url)
				opened++
				go func() {
					defer cancel()
					client := &http.Client{Timeout: 5 * time.Second}
					resp, err := client.Get(url)
					if err != nil {
						result <- err
						return
					}
					data, err := io.ReadAll(resp.Body)
					_ = resp.Body.Close()
					if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(data), "<html") {
						result <- fmt.Errorf("UI status %d, read error %v", resp.StatusCode, err) //nolint:errorlint // err can be nil here
						return
					}
					resp, err = client.Get(url + "api/views/overview")
					if err != nil {
						result <- err
						return
					}
					var view overview.View
					err = json.NewDecoder(resp.Body).Decode(&view)
					_ = resp.Body.Close()
					if err != nil || resp.StatusCode != http.StatusOK {
						result <- fmt.Errorf("overview status %d, error %v", resp.StatusCode, err) //nolint:errorlint // err can be nil here
						return
					}
					if err := checkViewDiscoveryScope(view, tc.targets, tc.userLevel); err != nil {
						result <- err
						return
					}
					result <- nil
				}()
				return nil
			})
			cmd.SetContext(ctx)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(append(slices.Clone(tc.args), "--addr", "127.0.0.1:0"))
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if opened != 1 {
				t.Fatalf("opened browser %d times, want 1", opened)
			}
			select {
			case err := <-result:
				if err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatal("browser did not load the UI and overview")
			}
		})
	}
}

func TestView_BrowserFailureKeepsURLAvailable(t *testing.T) {
	userOverviewHome(t)
	testutil.Chdir(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out, warnings bytes.Buffer
	cmd := newViewCmdWithBrowser(func(string) error { cancel(); return errors.New("browser unavailable") })
	cmd.SetContext(ctx)
	cmd.SetOut(&out)
	cmd.SetErr(&warnings)
	cmd.SetArgs([]string{"--addr", "127.0.0.1:0"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Serving agnostic-ai at http://127.0.0.1:") || !strings.Contains(warnings.String(), "could not open a browser: browser unavailable") {
		t.Errorf("output = %q, warning = %q", out.String(), warnings.String())
	}
}

func checkViewDiscoveryScope(view overview.View, targets []string, userLevel bool) error {
	if !slices.Equal(view.Snapshot.Targets, targets) || strings.HasPrefix(view.Snapshot.Project.Name, "user (") != userLevel {
		return fmt.Errorf("snapshot = %+v, want targets %v, user %v", view.Snapshot, targets, userLevel)
	}
	shared, local := false, false
	for _, section := range view.Sections {
		for _, item := range section.Items {
			if item.Kind == "skill" && item.Name == "review" {
				shared = true
			}
			if item.Kind == "rule" && item.Name == "local-rule" {
				local = true
			}
		}
	}
	if shared != userLevel || local != userLevel {
		return fmt.Errorf("shared/local specs = %v/%v, want both %v", shared, local, userLevel)
	}
	return nil
}

func TestView_ReusesOnlyMatchingServer(t *testing.T) {
	userOverviewHome(t)
	userRoot, err := userSourceRoot(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	other := t.TempDir()
	writeFile(t, filepath.Join(other, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	for _, tc := range []struct {
		name      string
		server    *viewServer
		args      []string
		wantError string
		wantOpen  bool
		wantProbe bool
	}{
		{name: "same project", server: &viewServer{OK: true, Root: project, UI: true}, args: []string{"--dir", project}, wantOpen: true, wantProbe: true},
		{name: "other project", server: &viewServer{OK: true, Root: other, UI: true}, args: []string{"--dir", project, "--addr", defaultServeAddr}, wantError: other, wantProbe: true},
		{name: "other scope", server: &viewServer{OK: true, Root: project, UserLevel: true, UI: true}, args: []string{"--dir", project, "--addr", defaultServeAddr}, wantError: project, wantProbe: true},
		{name: "same global", server: &viewServer{OK: true, Root: userRoot, UserLevel: true, UI: true}, args: []string{"--scope", "user"}, wantOpen: true, wantProbe: true},
		{name: "project on user port", server: &viewServer{OK: true, Root: project, UI: true}, args: []string{"--scope", "user", "--addr", defaultServeAddr}, wantError: project, wantProbe: true},
		{name: "api-only server", server: &viewServer{OK: true, Root: project}, args: []string{"--dir", project, "--addr", defaultServeAddr}, wantError: "without the web interface", wantProbe: true},
		{name: "no server", args: []string{"--dir", project, "--addr", "127.0.0.1:0"}, wantOpen: true, wantProbe: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opened, probed := false, false
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cmd := newViewCmdWithBrowserAndProbe(func(string) error { opened = true; cancel(); return nil }, func(string, time.Duration) *viewServer { probed = true; return tc.server })
			cmd.SetContext(ctx)
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)
			err := cmd.Execute()
			if tc.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError) || !strings.Contains(err.Error(), "--addr")) {
				t.Errorf("error = %v", err)
			}
			if opened != tc.wantOpen || probed != tc.wantProbe {
				t.Errorf("opened=%t probed=%t", opened, probed)
			}
			if tc.server != nil && tc.wantOpen && !strings.Contains(out.String(), "Using agnostic-ai at") {
				t.Errorf("output = %q", out.String())
			}
		})
	}
}

func TestView_ReusesSameProjectSpelledInOtherCase(t *testing.T) {
	project := filepath.Join(t.TempDir(), "MyProj")
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	lower := filepath.Join(filepath.Dir(project), "myproj")
	if _, err := os.Stat(lower); err != nil {
		t.Skip("the file system is case-sensitive")
	}
	opened := false
	cmd := newViewCmdWithBrowserAndProbe(func(string) error { opened = true; return nil }, func(string, time.Duration) *viewServer {
		return &viewServer{OK: true, Root: lower, UI: true}
	})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dir", project})
	if err := cmd.Execute(); err != nil || !opened {
		t.Fatalf("opened=%t err=%v", opened, err)
	}
}

func TestView_ReusesUserServerForRelativeHome(t *testing.T) {
	source := filepath.Join(userOverviewHome(t), "source")
	t.Chdir(filepath.Dir(source))
	t.Setenv("AGNOSTIC_AI_HOME", filepath.Base(source))
	opened := false
	cmd := newViewCmdWithBrowserAndProbe(func(string) error { opened = true; return nil }, func(string, time.Duration) *viewServer {
		return &viewServer{OK: true, Root: source, UserLevel: true, UI: true}
	})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--scope", "user"})
	if err := cmd.Execute(); err != nil || !opened {
		t.Fatalf("opened=%t err=%v", opened, err)
	}
}

func TestView_ProbesAgainWhenTheAddressIsTaken(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	for _, tc := range []struct {
		name      string
		late      *viewServer
		wantError string
	}{
		{name: "slow matching server", late: &viewServer{OK: true, Root: project, UI: true}},
		{name: "unrelated service", wantError: "listen on"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var timeouts []time.Duration
			opened := false
			cmd := newViewCmdWithBrowserAndProbe(func(string) error { opened = true; return nil }, func(_ string, timeout time.Duration) *viewServer {
				timeouts = append(timeouts, timeout)
				if len(timeouts) == 1 {
					return nil
				}
				return tc.late
			})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{"--dir", project, "--addr", ln.Addr().String()})
			err := cmd.Execute()
			if len(timeouts) != 2 || timeouts[1] <= timeouts[0] {
				t.Fatalf("probe timeouts = %v", timeouts)
			}
			if tc.wantError == "" && (err != nil || !opened) {
				t.Errorf("opened=%t err=%v", opened, err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError) || opened) {
				t.Errorf("opened=%t err=%v", opened, err)
			}
		})
	}
}

func TestProbeViewServer_ReadsTheRealHealthEndpoint(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	src, err := openAuthoritySource(project, false)
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	srv := httptest.NewServer(newServeMux(src.load, authority.HandlerOptions{Root: src.root, ConfigFiles: src.configFiles, UIFiles: webui.Files()}, serveMuxOptions{compareInstalled: true}))
	defer srv.Close()
	got := probeViewServer(strings.TrimPrefix(srv.URL, "http://"), time.Second)
	if got == nil || got.UserLevel || !got.UI || !sameProjectRoot(got.Root, project) {
		t.Fatalf("probe = %+v", got)
	}
}

func TestServeMux_HealthSkipsTheAPIQueue(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(serializeAPITestRoutes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/slow" {
			close(started)
			<-release
		}
	})))
	defer srv.Close()
	defer close(release)
	go func() {
		if resp, err := http.Get(srv.URL + "/api/slow"); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get(srv.URL + authority.HealthPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func TestUIAlias_InHelpAndCompletion(t *testing.T) {
	root := NewRootCmd("test")
	cmd, _, err := root.Find([]string{"ui"})
	if err != nil || cmd.Name() != "view" {
		t.Fatalf("ui resolves to %v, %v", cmd, err)
	}
	if !slices.Contains(cmd.Aliases, "ui") {
		t.Errorf("aliases = %v", cmd.Aliases)
	}
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "alias: ui") {
		t.Error("ui missing from root help")
	}
	out.Reset()
	root = NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{cobra.ShellCompRequestCmd, "u"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(out.String(), "\n"), "ui\t"+cmd.Short) {
		t.Errorf("completion for u = %q", out.String())
	}
}

func TestProbeViewServer_IgnoresUnrelatedService(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()
	if got := probeViewServer(strings.TrimPrefix(srv.URL, "http://"), time.Second); got != nil {
		t.Errorf("probe = %+v", got)
	}
}

func freeLoopbackAddrs(t *testing.T, n int) []string {
	t.Helper()
	var addrs []string
	// Each listener stays open until all are taken: closing one first lets
	// the system hand out the same port again.
	for range n {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ln.Close() }()
		addrs = append(addrs, ln.Addr().String())
	}
	return addrs
}

func runViewOnPorts(t *testing.T, ports []string, servers map[string]*viewServer, args ...string) (string, string, error) {
	t.Helper()
	return runViewOnPortsWithProbe(t, ports, func(addr string, _ time.Duration) *viewServer { return servers[addr] }, time.Now, args...)
}

func runViewOnPortsWithProbe(t *testing.T, ports []string, probe func(string, time.Duration) *viewServer, now func() time.Time, args ...string) (string, string, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opened := ""
	cmd := newViewCmdWithPorts(func(url string) error { opened = openedPage(url); cancel(); return nil }, probe, ports, now)
	cmd.SetContext(ctx)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return opened, out.String(), err
}

func TestView_OpensAnotherConfigurationOnTheNextFreePort(t *testing.T) {
	userOverviewHome(t)
	userRoot, err := userSourceRoot(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	other := t.TempDir()
	writeFile(t, filepath.Join(other, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	for _, tc := range []struct {
		name    string
		running *viewServer
		args    []string
	}{
		{name: "user after a project", running: &viewServer{OK: true, Root: project, UI: true}, args: []string{"--scope", "user"}},
		{name: "project after global", running: &viewServer{OK: true, Root: userRoot, UserLevel: true, UI: true}, args: []string{"--dir", project}},
		{name: "second project", running: &viewServer{OK: true, Root: other, UI: true}, args: []string{"--dir", project}},
		{name: "api-only server of the same project", running: &viewServer{OK: true, Root: project}, args: []string{"--dir", project}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ports := freeLoopbackAddrs(t, 2)
			opened, out, err := runViewOnPorts(t, ports, map[string]*viewServer{ports[0]: tc.running}, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			want := "http://" + ports[1] + "/"
			if opened != want || !strings.Contains(out, "Serving agnostic-ai at "+want) {
				t.Errorf("opened %q, output %q, want %s", opened, out, want)
			}
		})
	}
}

func TestView_ReusesMatchingServerOnALaterPort(t *testing.T) {
	userOverviewHome(t)
	userRoot, err := userSourceRoot(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	ports := freeLoopbackAddrs(t, 3)
	servers := map[string]*viewServer{
		ports[1]: {OK: true, Root: project, UI: true},
		ports[2]: {OK: true, Root: userRoot, UserLevel: true, UI: true},
	}
	opened, out, err := runViewOnPorts(t, ports, servers, "--scope", "user")
	if err != nil {
		t.Fatal(err)
	}
	want := "http://" + ports[2] + "/"
	if opened != want || !strings.Contains(out, "Using agnostic-ai at "+want) || strings.Contains(out, "Serving") {
		t.Errorf("opened %q, output %q, want reuse of %s", opened, out, want)
	}
}

func TestView_SkipsAPortHeldByAnotherProcess(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	ports := append([]string{held.Addr().String()}, freeLoopbackAddrs(t, 1)...)
	opened, _, err := runViewOnPorts(t, ports, nil, "--dir", project)
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://" + ports[1] + "/"; opened != want {
		t.Errorf("opened %q, want %s", opened, want)
	}
}

func TestView_FailsWhenEveryPortServesAnotherConfiguration(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	other := t.TempDir()
	ports := freeLoopbackAddrs(t, 2)
	servers := map[string]*viewServer{
		ports[0]: {OK: true, Root: other, UI: true},
		ports[1]: {OK: true, Root: other, UI: true},
	}
	opened, _, err := runViewOnPorts(t, ports, servers, "--dir", project)
	if err == nil || !strings.Contains(err.Error(), ports[0]) || !strings.Contains(err.Error(), ports[1]) || !strings.Contains(err.Error(), "--addr") {
		t.Errorf("error = %v", err)
	}
	if opened != "" {
		t.Errorf("opened %q", opened)
	}
}

func TestView_ExplicitAddrDoesNotMoveToAnotherPort(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	other := t.TempDir()
	ports := freeLoopbackAddrs(t, 2)
	opened, _, err := runViewOnPorts(t, ports, map[string]*viewServer{ports[0]: {OK: true, Root: other, UI: true}}, "--dir", project, "--addr", ports[0])
	if err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("error = %v", err)
	}
	if opened != "" {
		t.Errorf("opened %q", opened)
	}
}

func TestViewPortCandidates_ScanAFixedLoopbackRange(t *testing.T) {
	got := viewPortCandidates()
	if len(got) != viewPortScan || got[0] != defaultServeAddr || got[len(got)-1] != fmt.Sprintf("127.0.0.1:%d", 4310+viewPortScan-1) {
		t.Errorf("candidates = %v", got)
	}
}

func TestView_ScanRechecksATakenPortAfterTheBindFails(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	other := t.TempDir()
	for _, tc := range []struct {
		name     string
		late     *viewServer
		wantPort int
		wantText string
	}{
		{name: "another configuration started", late: &viewServer{OK: true, Root: other, UI: true}, wantPort: 1, wantText: "Serving agnostic-ai at "},
		{name: "the same configuration started", late: &viewServer{OK: true, Root: project, UI: true}, wantPort: 0, wantText: "Using agnostic-ai at "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = held.Close() }()
			ports := append([]string{held.Addr().String()}, freeLoopbackAddrs(t, 1)...)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opened := ""
			probes := map[string]int{}
			cmd := newViewCmdWithPorts(func(url string) error { opened = openedPage(url); cancel(); return nil }, func(addr string, _ time.Duration) *viewServer {
				probes[addr]++
				if addr == ports[0] && probes[addr] > 1 {
					return tc.late
				}
				return nil
			}, ports, time.Now)
			cmd.SetContext(ctx)
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(io.Discard)
			cmd.SetArgs([]string{"--dir", project})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			want := "http://" + ports[tc.wantPort] + "/"
			if opened != want || !strings.Contains(out.String(), tc.wantText+want) {
				t.Errorf("opened %q, output %q, want %s", opened, out.String(), want)
			}
			if probes[ports[0]] != 2 {
				t.Errorf("probes = %v, want a recheck of %s", probes, ports[0])
			}
		})
	}
}

func TestView_ScanKeepsTheBindErrorWhenNoPortOpens(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	var ports []string
	for range 2 {
		held, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = held.Close() }()
		ports = append(ports, held.Addr().String())
	}
	_, _, err := runViewOnPorts(t, ports, nil, "--dir", project)
	var listenErr *net.OpError
	if !errors.As(err, &listenErr) || listenErr.Op != "listen" {
		t.Fatalf("error = %v, want the wrapped listen error", err)
	}
	if !strings.Contains(err.Error(), "--addr") || strings.Contains(err.Error(), "another configuration") {
		t.Errorf("error = %v", err)
	}
}

func heldLoopbackAddrs(t *testing.T, n int) []string {
	t.Helper()
	var addrs []string
	for range n {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		addrs = append(addrs, ln.Addr().String())
	}
	return addrs
}

func TestView_ScanWaitsForASlowServerOfTheSameConfiguration(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	ports := append(heldLoopbackAddrs(t, 1), freeLoopbackAddrs(t, 1)...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opened := ""
	cmd := newViewCmdWithPorts(func(url string) error { opened = openedPage(url); cancel(); return nil }, func(addr string, timeout time.Duration) *viewServer {
		if addr == ports[0] && timeout >= 500*time.Millisecond {
			return &viewServer{OK: true, Root: project, UI: true}
		}
		return nil
	}, ports, time.Now)
	cmd.SetContext(ctx)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"--dir", project})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if want := "http://" + ports[0] + "/"; opened != want {
		t.Errorf("opened %q, want reuse of the slow server at %s", opened, want)
	}
}

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func TestView_ScanBoundsRechecksOfSlowOtherConfigurations(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	other := t.TempDir()
	held := heldLoopbackAddrs(t, 6)
	ports := append(slices.Clone(held), freeLoopbackAddrs(t, 1)...)
	clock := &fakeClock{now: time.Unix(0, 0)}
	probes := map[string]int{}
	var rechecks time.Duration
	opened, _, err := runViewOnPortsWithProbe(t, ports, func(addr string, timeout time.Duration) *viewServer {
		if probes[addr]++; probes[addr] == 1 {
			return nil
		}
		clock.now = clock.now.Add(timeout)
		rechecks += timeout
		return &viewServer{OK: true, Root: other, UI: true}
	}, clock.Now, "--dir", project)
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://" + ports[len(held)] + "/"; opened != want {
		t.Errorf("opened %q, want %s", opened, want)
	}
	if limit := viewBusyProbeTimeout + time.Duration(len(held)-1)*viewProbeTimeout; rechecks > limit {
		t.Errorf("rechecks waited %v in total, want at most %v", rechecks, limit)
	}
}

func TestView_ScanFastRejectKeepsTheBudgetForASlowMatch(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	ports := append(heldLoopbackAddrs(t, 2), freeLoopbackAddrs(t, 1)...)
	clock := &fakeClock{now: time.Unix(0, 0)}
	probes := map[string]int{}
	opened, out, err := runViewOnPortsWithProbe(t, ports, func(addr string, timeout time.Duration) *viewServer {
		if probes[addr]++; probes[addr] == 1 {
			return nil
		}
		if addr == ports[0] {
			clock.now = clock.now.Add(time.Millisecond)
			return nil
		}
		if timeout < 4*time.Second {
			clock.now = clock.now.Add(timeout)
			return nil
		}
		clock.now = clock.now.Add(4 * time.Second)
		return &viewServer{OK: true, Root: project, UI: true}
	}, clock.Now, "--dir", project)
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://" + ports[1] + "/"; opened != want || strings.Contains(out, "Serving") {
		t.Errorf("opened %q, output %q, want reuse of %s", opened, out, want)
	}
}

// view runs serve as a command of its own, outside the root, so the
// root's version has to reach /api/health another way.
func TestView_HealthNamesTheRootVersion(t *testing.T) {
	userOverviewHome(t)
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [codex]\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type identity struct {
		Version  string `json:"version"`
		DevBuild string `json:"devBuild"`
	}
	health := make(chan identity, 1)
	view := newViewCmdWithPorts(func(url string) error {
		url = openedPage(url)
		go func() {
			defer cancel()
			var got identity
			defer func() { health <- got }()
			resp, err := http.Get(url + "api/health")
			if err != nil {
				t.Errorf("read health: %v", err)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
				t.Errorf("decode health: %v", err)
			}
		}()
		return nil
	}, func(string, time.Duration) *viewServer { return nil }, freeLoopbackAddrs(t, 1), time.Now)
	root := &cobra.Command{Use: "agnostic-ai", Version: "0.92.0", SilenceErrors: true, SilenceUsage: true}
	root.AddCommand(view)
	root.SetContext(ctx)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"view", "--dir", project})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	got := <-health
	if got.Version != "0.92.0" {
		t.Errorf("health version = %q, want 0.92.0", got.Version)
	}
	// A test binary is no published release.
	if want := companionapp.DevBuild(); want == "" || got.DevBuild != want {
		t.Errorf("health devBuild = %q, want %q", got.DevBuild, want)
	}
}

func TestView_CompanionOpensOnlyItsOwnVersion(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AGNOSTIC_AI_HOME", root)
	var out bytes.Buffer
	cmd := newViewCmdWithPorts(func(string) error {
		t.Error("view opened a browser before the companion checked readiness")
		return nil
	}, func(addr string, _ time.Duration) *viewServer {
		version := "0.96.0"
		if addr == "127.0.0.1:4311" {
			version = "0.97.0"
		}
		return &viewServer{OK: true, Root: root, UserLevel: true, UI: true, Version: version}
	}, []string{"127.0.0.1:4310", "127.0.0.1:4311"}, time.Now)
	cmd.Version = "0.97.0"
	cmd.SetOut(&out)
	t.Setenv("AGNOSTIC_AI_COMPANION_VIEW", "1")
	cmd.SetArgs([]string{"--scope", "user"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "http://127.0.0.1:4311/\n" {
		t.Errorf("dashboard address = %q", got)
	}
}

func TestView_CompanionServesFreshHomeWithoutCreatingConfig(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "my user-level config")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AGNOSTIC_AI_HOME", source)
	t.Setenv("AGNOSTIC_AI_COMPANION_VIEW", "1")
	t.Chdir(home)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := newViewCmdWithBrowser(func(string) error { return errors.New("the companion opens the browser") })
	cmd.Version = "0.97.0"
	cmd.SetContext(ctx)
	cmd.SetArgs([]string{"--scope", "user", "--addr", "127.0.0.1:0"})
	reader, output := io.Pipe()
	defer func() { _ = reader.Close() }()
	cmd.SetOut(output)
	cmd.SetErr(io.Discard)
	done := make(chan error, 1)
	go func() {
		err := cmd.Execute()
		_ = output.CloseWithError(err)
		done <- err
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("view: %v", err)
		}
	}()
	url, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	addr := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(url), "http://"), "/")
	health := probeViewServer(addr, time.Second)
	if health == nil || !health.UserLevel || !health.UI || health.Version != cmd.Version || !sameProjectRoot(health.Root, source) {
		t.Errorf("dashboard health = %+v; want version %s serving %s", health, cmd.Version, source)
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Errorf("user source was created or unreadable: %v", err)
	}
}
