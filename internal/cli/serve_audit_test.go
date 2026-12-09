package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/term"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestServe_FailsBeforeListeningOutsideAProject(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	sub := filepath.Join(project, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"empty folder": t.TempDir(), "project subfolder": sub} {
		testutil.Chdir(t, dir)
		out, err := runCLI(t, "serve", "--addr", "127.0.0.1:0")
		if errs.CodeOf(err) != errs.CodeConfigMissing || strings.Contains(out, "Serving") {
			t.Errorf("%s: error = %v, output %q; want AAI-003 and no listener", name, err, out)
		}
	}
}

func TestServe_MissingConfigNamesTheDirFolderAndNotTheLaunchProject(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	launchProject, other := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(launchProject, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(other, "project", "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(other, "project", "sub", "keep"), "")
	writeFile(t, filepath.Join(launchProject, "sub", "keep"), "")
	testutil.Chdir(t, filepath.Join(launchProject, "sub"))
	resolved := func(dir string) string {
		t.Helper()
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return real
	}
	empty, inProject, launch := resolved(t.TempDir()), resolved(filepath.Join(other, "project")), resolved(launchProject)
	missing := "[AAI-003] read config: no agnostic-ai.yaml or agnostic.config.yaml in "
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"an empty --dir folder", []string{"--dir", empty},
			missing + empty + "\n  fix: Run `agnostic-ai init` in " + empty + " to scaffold a config."},
		{"a --dir subfolder of another project", []string{"--dir", filepath.Join(inProject, "sub")},
			missing + filepath.Join(inProject, "sub") + "\n  fix: that folder is inside the agnostic-ai project at " + inProject + "; pass --dir " + inProject + "."},
		{"no --dir, as before", nil,
			missing + ".\n  fix: this directory is inside the agnostic-ai project at " + launch + "; run the command from there."},
	} {
		_, err := runCLI(t, append([]string{"serve", "--addr", "127.0.0.1:0"}, tc.args...)...)
		if err == nil {
			t.Errorf("%s: serve started", tc.name)
			continue
		}
		if got := ErrorText(err); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestServe_StartsWithAConfigErrorThePageReports(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [not-a-tool]\n")
	root := NewRootCmd("test")
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(""))
	root.SetArgs([]string{"serve", "--api-only", "--addr", "127.0.0.1:0", "--stop-with-stdin"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "Serving agnostic-ai at ") {
		t.Errorf("serve with an invalid config = %q, %v; want it to start as before", out.String(), err)
	}
}

func TestServe_SaysWhatToDoWhenTheAddressIsInUse(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	other := t.TempDir()
	for name, identity := range map[string]*viewServer{
		"another program":      nil,
		"an agnostic-ai serve": {OK: true, Root: other, UI: true},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		if identity != nil {
			servePeer(t, ln, *identity)
		} else {
			t.Cleanup(func() { _ = ln.Close() })
		}
		_, err = runCLI(t, "serve", "--addr", addr)
		if err == nil {
			t.Fatalf("%s: serve started on a taken address", name)
		}
		text := err.Error()
		if strings.Contains(text, "listen tcp") || !strings.Contains(text, addr+" is already in use") || !strings.Contains(text, "--addr 127.0.0.1:<port>") {
			t.Errorf("%s: error = %q", name, text)
		}
		if named := strings.Contains(text, other); named != (identity != nil) {
			t.Errorf("%s: error = %q, names the served root = %t", name, text, named)
		}
		// view finds the listen error underneath.
		var listenErr *net.OpError
		if !errors.As(err, &listenErr) || listenErr.Op != "listen" {
			t.Errorf("%s: error %v does not wrap the listen error", name, err)
		}
	}
}

func TestServe_DoesNotFollowARedirectFromTheTakenAddress(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	elsewhere := t.TempDir()
	var asked atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_ = json.NewEncoder(w).Encode(viewServer{OK: true, Root: elsewhere, UI: true})
	}))
	defer target.Close()
	holder := httptest.NewServer(http.RedirectHandler(target.URL+"/api/health", http.StatusFound))
	defer holder.Close()
	addr := holder.Listener.Addr().String()

	_, err := runCLI(t, "serve", "--addr", addr)
	if err == nil || !strings.Contains(err.Error(), addr+" is already in use;") || strings.Contains(err.Error(), elsewhere) {
		t.Errorf("error = %v, want the taken address without the redirect target's root", err)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the redirect target got %d requests, want none", n)
	}
}

func TestServe_LeavesOutARootThatIsNotAPlainPath(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	for _, root := range []string{"/tmp/x\nerror: run this", "/tmp/x\x1b[2Jgone", "/tmp/x\U0000202Egnp", "not/absolute"} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		servePeer(t, ln, viewServer{OK: true, Root: root, UI: true})
		addr := ln.Addr().String()
		_, err = runCLI(t, "serve", "--addr", addr)
		want := addr + " is already in use; pass --addr 127.0.0.1:<port>, or run agnostic-ai view to reuse a running server"
		if err == nil || err.Error() != want {
			t.Errorf("root %q: error = %q, want %q", root, err, want)
		}
	}
}

func TestServe_TakenAddressPointsToTheConfigurationThisRunAskedFor(t *testing.T) {
	silence(t)
	home := t.TempDir()
	t.Setenv(envUserRoot, home)
	launchProject, asked, other := t.TempDir(), t.TempDir(), t.TempDir()
	for _, project := range []string{launchProject, asked} {
		writeFile(t, filepath.Join(project, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\n")
	}
	testutil.Chdir(t, launchProject)
	for _, tc := range []struct {
		name   string
		holder viewServer
		args   []string
		want   func(addr string) string
	}{
		{"--dir, held by that project's server", viewServer{OK: true, Root: asked, UI: true}, []string{"--dir", asked}, func(addr string) string {
			return "; open http://" + addr + "/, or pass --addr 127.0.0.1:<port> to start another"
		}},
		{"--dir, held by that project without a page", viewServer{OK: true, Root: asked}, []string{"--dir", asked}, func(string) string {
			return "; pass --addr 127.0.0.1:<port>, or run agnostic-ai view --dir '" + asked + "' to reuse a running server"
		}},
		{"--dir, held by another project", viewServer{OK: true, Root: other, UI: true}, []string{"--dir", asked}, func(string) string {
			return "; pass --addr 127.0.0.1:<port>, or run agnostic-ai view --dir '" + asked + "' to reuse a running server"
		}},
		{"--scope user, held by a project", viewServer{OK: true, Root: home, UI: true}, []string{"--scope", "user"}, func(string) string {
			return "; pass --addr 127.0.0.1:<port>, or run agnostic-ai view --scope user to reuse a running server"
		}},
		{"--scope user, held by the user server", viewServer{OK: true, Root: home, UI: true, UserLevel: true}, []string{"--scope", "user"}, func(addr string) string {
			return "; open http://" + addr + "/, or pass --addr 127.0.0.1:<port> to start another"
		}},
	} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		servePeer(t, ln, tc.holder)
		addr := ln.Addr().String()
		_, err = runCLI(t, append([]string{"serve", "--addr", addr}, tc.args...)...)
		want := addr + " is already in use by an agnostic-ai server for " + tc.holder.Root + tc.want(addr)
		if err == nil || err.Error() != want {
			t.Errorf("%s:\n got %v\nwant %s", tc.name, err, want)
		}
	}
}

func TestDirFlag_NamesAMissingFolderInOneMessage(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	missing := filepath.Join(t.TempDir(), "gone")
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "x")
	for _, args := range [][]string{{"serve", "--addr", "127.0.0.1:0"}, {"mcp", "tools"}} {
		_, err := runCLI(t, append(args, "--dir", missing)...)
		if want := "[AAI-302] --dir " + missing + ": no such directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %v, want %q", args, err, want)
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v: error %v does not wrap the missing file error", args, err)
		}
		_, err = runCLI(t, append(args, "--dir", file)...)
		if want := "[AAI-302] --dir " + file + ": not a directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %v, want %q", args, err, want)
		}
	}
}

func TestServe_HelpSaysServeAndPointsToView(t *testing.T) {
	out, err := runCLI(t, "serve", "--help")
	if err != nil {
		t.Fatal(err)
	}
	long, _, _ := strings.Cut(out, "\nUsage:")
	if strings.Contains(long, "  ") || !strings.Contains(long, "agnostic-ai view") {
		t.Errorf("long help = %q", long)
	}
	if short := newServeCmd().Short; !strings.HasPrefix(short, "Serve ") {
		t.Errorf("short help = %q", short)
	}
}

func TestServe_QuietPrintsOnlyTheAddress(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	for _, tc := range []struct {
		flag  string
		lines int
	}{{"-q", 1}, {"", 4}} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		root := NewRootCmd("test")
		var out strings.Builder
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetContext(ctx)
		args := []string{"serve", "--api-only", "--addr", "127.0.0.1:0"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%q: %v", tc.flag, err)
		}
		got := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(got) != tc.lines || !strings.HasPrefix(got[0], "Serving agnostic-ai at http://127.0.0.1:") {
			t.Errorf("%q: output = %q, want %d lines starting with the address", tc.flag, out.String(), tc.lines)
		}
	}
}

func TestServe_AddressErrorsArePlainAndSayTheAcceptedForm(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	for addr, want := range map[string]string{
		"127.0.0.1":                   "--addr needs host:port, for example 127.0.0.1:4310",
		"[::1":                        "--addr needs host:port, for example 127.0.0.1:4310",
		"127.0.0.1:99999":             "--addr: port 99999 is out of range (1 to 65535)",
		"[::1]:123456789012345678901": "--addr: port 123456789012345678901 is out of range (1 to 65535)",
		"127.0.0.1:no-such-service":   "--addr: unknown port no-such-service; use a number from 1 to 65535",
		"127.0.0.1:-1":                "--addr: unknown port -1; use a number from 1 to 65535",
		"127.0.0.1:a\x07":             `--addr: unknown port "a\a"; use a number from 1 to 65535`,
		"localhost:43177":             "--addr localhost:43177 must use a loopback IP, for example 127.0.0.1:43177",
		":4310":                       "--addr :4310 must use a loopback IP, for example 127.0.0.1:4310",
		"0.0.0.0:0":                   "--addr 0.0.0.0:0 must use a loopback IP, for example 127.0.0.1:0",
		"local\x1bhost:1":             `--addr "local\x1bhost:1" must use a loopback IP, for example 127.0.0.1:1`,
	} {
		for _, args := range [][]string{{"serve", "--addr", addr}, {"view", "--json", "--addr", addr}} {
			_, err := runCLI(t, args...)
			if err == nil || err.Error() != "[AAI-302] "+want {
				t.Errorf("%q: error = %v, want %q", args, err, want)
			}
			if err != nil && !strings.Contains(ErrorText(err), "\n  fix: ") {
				t.Errorf("%q: no fix line in %q", args, ErrorText(err))
			}
		}
	}
}

func TestView_NamesAMissingDirFolderAsServeDoes(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	missing := filepath.Join(t.TempDir(), "gone")
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "x")
	// A zero width space does not print and is legal in a file name on
	// every platform; Windows refuses ESC with another error.
	odd := filepath.Join(t.TempDir(), "gone\U0000200B")
	for _, args := range [][]string{{"view", "--json"}, {"view", "--addr", "127.0.0.1:0"}, {"serve", "--addr", "127.0.0.1:0"}, {"mcp", "tools"}} {
		_, err := runCLI(t, append(args, "--dir", missing)...)
		if want := "[AAI-302] --dir " + missing + ": no such directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %v, want %q", args, err, want)
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v: error %v does not wrap the missing file error", args, err)
		}
		_, err = runCLI(t, append(args, "--dir", file)...)
		if want := "[AAI-302] --dir " + file + ": not a directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %v, want %q", args, err, want)
		}
		_, err = runCLI(t, append(args, "--dir", odd)...)
		if want := "[AAI-302] --dir " + strconv.Quote(odd) + ": no such directory"; err == nil || err.Error() != want {
			t.Errorf("%v: error = %q, want %q", args, err, want)
		}
	}
}

func TestPrintableArg_QuotesWhatATerminalWouldActOn(t *testing.T) {
	for in, want := range map[string]string{
		"/tmp/project":          "/tmp/project",
		"/tmp/gone\x1b[2J":      `"/tmp/gone\x1b[2J"`,
		"localhost:\n80":        `"localhost:\n80"`,
		"/tmp/gone\U0000200B":   "\"/tmp/gone\\" + "u200b\"",
		"/tmp/caf\U000000E9 et": "/tmp/caf\U000000E9 et",
	} {
		if got := term.Printable(in); got != want {
			t.Errorf("term.Printable(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDirFlag_EmptyValueReadsTheCurrentFolder(t *testing.T) {
	silence(t)
	t.Setenv(envUserRoot, t.TempDir())
	testutil.Chdir(t, t.TempDir())
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	for _, args := range [][]string{{"view", "--json", "--dir="}, {"mcp", "tools", "--dir="}} {
		if _, err := runCLI(t, args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	// serve starts and stops at once on a canceled context.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := NewRootCmd("test")
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetContext(ctx)
	root.SetArgs([]string{"serve", "--dir=", "--api-only", "--addr", "127.0.0.1:0"})
	if err := root.Execute(); err != nil {
		t.Errorf("serve --dir=: %v", err)
	}
}

func TestServe_LoopbackExampleUsesTheResolvedPort(t *testing.T) {
	// Some resolvers take a port name with a control character, such as
	// a newline before 80, as port 80.
	saved := lookupServePort
	t.Cleanup(func() { lookupServePort = saved })
	lookupServePort = func(_, service string) (int, error) {
		if service == "\n80" || service == "web" {
			return 80, nil
		}
		return 0, errors.New("unknown port")
	}
	for addr, want := range map[string]string{
		"localhost:\n80":  `--addr "localhost:\n80" must use a loopback IP, for example 127.0.0.1:80`,
		"localhost:web":   "--addr localhost:web must use a loopback IP, for example 127.0.0.1:80",
		"localhost:":      "--addr localhost: must use a loopback IP, for example 127.0.0.1:0",
		"localhost:00080": "--addr localhost:00080 must use a loopback IP, for example 127.0.0.1:80",
	} {
		if err := validateServeAddr(addr); err == nil || err.Error() != "[AAI-302] "+want {
			t.Errorf("%q: error = %q, want %q", addr, err, want)
		}
	}
}

func TestServe_WordsASwitchBackAddressLikeAnAddr(t *testing.T) {
	silence(t)
	cmd := newServeCmd()
	cmd.SetArgs([]string{"--addr", "127.0.0.1:0", "--switch-back", "127.0.0.1"})
	err := cmd.Execute()
	if err == nil || err.Error() != "[AAI-302] --switch-back needs host:port, for example 127.0.0.1:4310" {
		t.Errorf("error = %v", err)
	}
	if err != nil && (errs.CodeOf(err) != errs.CodeFlagConflict || !strings.Contains(ErrorText(err), "\n  fix: ")) {
		t.Errorf("want the flag error code and a fix line: %q", ErrorText(err))
	}
}
